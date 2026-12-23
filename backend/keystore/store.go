package keystore

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	openpgp "github.com/ProtonMail/go-crypto/openpgp/v2"
	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/developaaah/pgp-manager/backend/config"
	"github.com/developaaah/pgp-manager/backend/gnupg"
	"github.com/developaaah/pgp-manager/backend/model"
)

var ErrAlreadyExists = errors.New("key already in keystore")

const gnupgTimeout = 10 * time.Second

type Store struct {
	dir      string
	useGnupg bool
}

func New(cfg *config.Config) (*Store, error) {
	dir, err := StorageDir(cfg)
	if err != nil {
		return nil, fmt.Errorf("keystore: %w", err)
	}
	return &Store{
		dir:      dir,
		useGnupg: cfg.KeysDir == "",
	}, nil
}

func (s *Store) List() ([]*model.KeyInfo, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("keystore: %w", err)
	}

	var keys []*model.KeyInfo
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".asc" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, entry.Name()))
		if err != nil {
			slog.Warn("skipping unreadable key file", "file", entry.Name(), "error", err)
			continue
		}
		info, err := armoredToInfo(string(data))
		if err != nil {
			slog.Warn("skipping invalid key file", "file", entry.Name(), "error", err)
			continue
		}
		keys = append(keys, info)
	}

	if s.useGnupg && gnupg.IsAvailable() {
		keys = appendGnupgKeys(keys)
	}
	return keys, nil
}

func appendGnupgKeys(keys []*model.KeyInfo) []*model.KeyInfo {
	ctx, cancel := context.WithTimeout(context.Background(), gnupgTimeout)
	defer cancel()

	publicKeys, err := gnupg.ExportPublicKeys(ctx)
	if err != nil {
		slog.Debug("gpg export public keys failed (skipping)", "error", err)
	}
	secretKeys, err := gnupg.ExportSecretKeys(ctx)
	if err != nil {
		slog.Debug("gpg export secret keys failed (skipping)", "error", err)
	}

	listed := make(map[string]bool, len(keys))
	for _, key := range keys {
		listed[key.Fingerprint] = true
	}
	for _, armored := range slices.Concat(publicKeys, secretKeys) {
		info, err := armoredToInfo(armored)
		if err != nil {
			slog.Debug("skipping invalid gpg key", "error", err)
			continue
		}
		if listed[info.Fingerprint] {
			continue
		}
		listed[info.Fingerprint] = true
		keys = append(keys, info)
	}
	return keys
}

// Import returns the fingerprint together with ErrAlreadyExists for a known key.
func (s *Store) Import(armored string) (string, error) {
	armored = SanitizeArmored(armored)
	key, err := crypto.NewKeyFromArmored(armored)
	if err != nil {
		return "", fmt.Errorf("keystore: invalid armored key: %w", err)
	}

	fp := key.GetFingerprint()
	if s.contains(fp) {
		return fp, ErrAlreadyExists
	}
	if err := s.write(fp, armored); err != nil {
		return "", err
	}
	return fp, nil
}

func (s *Store) keyPath(fingerprint string) string {
	return filepath.Join(s.dir, fingerprint+".asc")
}

func (s *Store) contains(fingerprint string) bool {
	_, err := os.Stat(s.keyPath(fingerprint))
	return err == nil
}

func (s *Store) write(fingerprint, armored string) error {
	if err := os.WriteFile(s.keyPath(fingerprint), []byte(armored), 0600); err != nil {
		return fmt.Errorf("keystore: %w", err)
	}
	return nil
}

func (s *Store) importEntity(entity *openpgp.Entity) (string, error) {
	key, err := crypto.NewKeyFromEntity(entity)
	if err != nil {
		return "", err
	}
	fp := key.GetFingerprint()
	if s.contains(fp) {
		return fp, ErrAlreadyExists
	}
	armored, err := key.Armor()
	if err != nil {
		return "", err
	}
	if err := s.write(fp, armored); err != nil {
		return "", err
	}
	return fp, nil
}

// Packet types of a transferable key (RFC 9580 §10.1/§10.2).
var keyRingPacketTags = map[uint8]bool{
	2:  true, // signature
	5:  true, // secret key
	6:  true, // public key
	7:  true, // secret subkey
	13: true, // user ID
	14: true, // public subkey
	17: true, // user attribute
}

// parsePacketHeader reports ok=false for partial and indeterminate lengths:
// sanitizing only trusts packets whose extent is fully known.
func parsePacketHeader(b []byte) (tag uint8, hdrLen, bodyLen int, ok bool) {
	if len(b) < 2 || b[0]&0x80 == 0 {
		return 0, 0, 0, false
	}
	if b[0]&0x40 != 0 {
		tag = b[0] & 0x3F
		switch l := int(b[1]); {
		case l < 192:
			return tag, 2, l, true
		case l <= 223:
			if len(b) < 3 {
				return 0, 0, 0, false
			}
			return tag, 3, (l-192)<<8 + int(b[2]) + 192, true
		case l == 255:
			if len(b) < 6 {
				return 0, 0, 0, false
			}
			return tag, 6, int(b[2])<<24 | int(b[3])<<16 | int(b[4])<<8 | int(b[5]), true
		default:
			return tag, 0, 0, false // partial body length
		}
	}
	tag = (b[0] >> 2) & 0x0F
	switch b[0] & 0x03 {
	case 0:
		return tag, 2, int(b[1]), true
	case 1:
		if len(b) < 3 {
			return 0, 0, 0, false
		}
		return tag, 3, int(b[1])<<8 | int(b[2]), true
	case 2:
		if len(b) < 5 {
			return 0, 0, 0, false
		}
		return tag, 5, int(b[1])<<24 | int(b[2])<<16 | int(b[3])<<8 | int(b[4]), true
	default:
		return tag, 0, 0, false // indeterminate length
	}
}

// validPacketChain confirms a resync candidate: well-formed key-ring packets from
// i to exactly EOF.
func validPacketChain(body []byte, i int) bool {
	tag, _, _, ok := parsePacketHeader(body[i:])
	if !ok || !keyRingPacketTags[tag] {
		return false
	}
	for i < len(body) {
		_, headerLen, bodyLen, ok := parsePacketHeader(body[i:])
		if !ok || i+headerLen+bodyLen > len(body) {
			return false
		}
		i += headerLen + bodyLen
	}
	return i == len(body)
}

// SanitizeArmored drops proprietary packets of GnuPG exports (comment, ring-trust)
// that go-crypto rejects as "unknown critical packet type"; GnuPG drops them on
// import as well. Unreadable input is returned unchanged so that the regular
// parser produces its own error.
func SanitizeArmored(armoredBlock string) string {
	block, err := armor.Decode(strings.NewReader(armoredBlock))
	if err != nil {
		return armoredBlock
	}
	data, err := io.ReadAll(block.Body)
	if err != nil {
		return armoredBlock
	}

	var body bytes.Buffer
	changed := false
	i := 0
	for i < len(data) {
		tag, hdrLen, bodyLen, ok := parsePacketHeader(data[i:])
		if ok && i+hdrLen+bodyLen <= len(data) {
			if keyRingPacketTags[tag] {
				body.Write(data[i : i+hdrLen+bodyLen])
			} else {
				changed = true
			}
			i += hdrLen + bodyLen
			continue
		}
		// Resync at the next position holding a valid packet chain.
		changed = true
		j := i + 1
		for ; j < len(data); j++ {
			if validPacketChain(data, j) {
				break
			}
		}
		slog.Debug("keystore: sanitize: skipping unreadable data", "offset", i, "resync", j)
		i = j
	}
	if !changed || body.Len() == 0 {
		return armoredBlock
	}

	var out bytes.Buffer
	w, err := armor.Encode(&out, block.Type, nil)
	if err != nil {
		return armoredBlock
	}
	if _, err := w.Write(body.Bytes()); err != nil {
		return armoredBlock
	}
	if err := w.Close(); err != nil {
		return armoredBlock
	}
	return out.String()
}

// splitArmoredBlocks is needed because ReadArmoredKeyRing only parses the first
// block of its input.
func splitArmoredBlocks(armored string) []string {
	const beginMarker = "-----BEGIN PGP"
	const endMarker = "-----END PGP"
	var blocks []string
	rest := armored
	for {
		begin := strings.Index(rest, beginMarker)
		if begin == -1 {
			break
		}
		end := strings.Index(rest[begin:], endMarker)
		if end == -1 {
			break
		}
		tail := strings.Index(rest[begin+end+len(endMarker):], "-----")
		if tail == -1 {
			break
		}
		stop := begin + end + len(endMarker) + tail + len("-----")
		blocks = append(blocks, rest[begin:stop])
		rest = rest[stop:]
	}
	return blocks
}

func readAllEntities(armored string) (openpgp.EntityList, error) {
	var all openpgp.EntityList
	var lastErr error
	for _, block := range splitArmoredBlocks(armored) {
		entities, err := openpgp.ReadArmoredKeyRing(strings.NewReader(SanitizeArmored(block)))
		if err != nil {
			lastErr = err
			continue
		}
		all = append(all, entities...)
	}
	if len(all) == 0 {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, fmt.Errorf("no armored PGP blocks found")
	}
	return all, nil
}

func (s *Store) ImportAll(armored string) ([]string, error) {
	entities, err := readAllEntities(armored)
	if err != nil {
		return nil, fmt.Errorf("keystore: %w", err)
	}

	var fps []string
	var lastErr error
	dupCount := 0
	for _, entity := range entities {
		fp, err := s.importEntity(entity)
		switch {
		case errors.Is(err, ErrAlreadyExists):
			dupCount++
		case err != nil:
			lastErr = err
			continue
		}
		fps = append(fps, fp)
	}

	newCount := len(fps) - dupCount
	if newCount == 0 && lastErr != nil {
		return nil, fmt.Errorf("keystore: all imports failed: %w", lastErr)
	}
	if newCount == 0 && dupCount > 0 {
		return fps, ErrAlreadyExists
	}
	return fps, nil
}

func (s *Store) Preview(armored string) []model.KeyInfo {
	entities, err := readAllEntities(armored)
	if err != nil {
		return nil
	}
	var result []model.KeyInfo
	for _, entity := range entities {
		key, err := crypto.NewKeyFromEntity(entity)
		if err != nil {
			continue
		}
		arm, err := key.Armor()
		if err != nil {
			continue
		}
		info, err := armoredToInfo(arm)
		if err != nil {
			continue
		}
		info.AlreadyExists = s.contains(info.Fingerprint)
		result = append(result, *info)
	}
	return result
}

func (s *Store) ImportMultiple(armored string) []model.KeyImportEntry {
	entities, err := readAllEntities(armored)
	if err != nil {
		return []model.KeyImportEntry{{Error: fmt.Sprintf("keystore: invalid armored data: %v", err)}}
	}

	results := make([]model.KeyImportEntry, 0, len(entities))
	for _, entity := range entities {
		fp, err := s.importEntity(entity)
		switch {
		case errors.Is(err, ErrAlreadyExists):
			results = append(results, model.KeyImportEntry{Fingerprint: fp, UID: getUID(entity), Error: "already exists"})
		case err != nil:
			results = append(results, model.KeyImportEntry{Error: err.Error()})
		default:
			results = append(results, model.KeyImportEntry{Fingerprint: fp, UID: getUID(entity)})
		}
	}
	return results
}

func (s *Store) Delete(fingerprint string) error {
	if err := os.Remove(s.keyPath(fingerprint)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("keystore: %w", err)
	}
	return nil
}

func (s *Store) GetArmored(fingerprint string) (string, error) {
	data, err := os.ReadFile(s.keyPath(fingerprint))
	if err != nil {
		return "", fmt.Errorf("keystore: %w", err)
	}
	return string(data), nil
}

func armoredToInfo(armored string) (*model.KeyInfo, error) {
	key, err := crypto.NewKeyFromArmored(SanitizeArmored(armored))
	if err != nil {
		return nil, fmt.Errorf("armoredToInfo: %w", err)
	}

	info := &model.KeyInfo{
		Fingerprint: key.GetFingerprint(),
		IsPrivate:   key.IsPrivate(),
	}

	if entity := key.GetEntity(); entity != nil {
		for _, id := range entity.Identities {
			if id.UserId != nil {
				info.PrimaryUID = id.UserId.Name
				info.Email = id.UserId.Email
				break
			}
		}
		if entity.PrimaryKey != nil {
			info.CreatedAt = new(entity.PrimaryKey.CreationTime)
		}
		info.Subkeys = parseSubkeys(entity)
	}

	now := time.Now().Unix()
	if key.IsRevoked(now) {
		info.Status = "revoked"
	} else if key.IsExpired(now) {
		info.Status = "expired"
	} else {
		info.Status = "valid"
	}

	return info, nil
}

func parseSubkeys(entity *openpgp.Entity) []model.SubkeyInfo {
	var subkeys []model.SubkeyInfo
	for _, sub := range entity.Subkeys {
		var expiresAt *time.Time
		var usage []string
		if len(sub.Bindings) > 0 {
			binding := sub.Bindings[0].Packet
			if binding.KeyLifetimeSecs != nil {
				expiresAt = new(sub.PublicKey.CreationTime.Add(time.Duration(*binding.KeyLifetimeSecs) * time.Second))
			}
			if binding.FlagSign {
				usage = append(usage, "sign")
			}
			if binding.FlagEncryptCommunications || binding.FlagEncryptStorage {
				usage = append(usage, "encrypt")
			}
		}

		subkeys = append(subkeys, model.SubkeyInfo{
			Fingerprint: hex.EncodeToString(sub.PublicKey.Fingerprint),
			Algorithm:   algorithmLabel(sub.PublicKey),
			CreatedAt:   sub.PublicKey.CreationTime,
			ExpiresAt:   expiresAt,
			IsRevoked:   len(sub.Revocations) > 0,
			Usage:       usage,
		})
	}
	return subkeys
}

func algorithmLabel(pub *packet.PublicKey) string {
	bitLen, _ := pub.BitLength()
	switch pub.PubKeyAlgo {
	case packet.PubKeyAlgoRSA, packet.PubKeyAlgoRSAEncryptOnly, packet.PubKeyAlgoRSASignOnly:
		return fmt.Sprintf("RSA-%d", bitLen)
	case packet.PubKeyAlgoElGamal:
		return fmt.Sprintf("ElGamal-%d", bitLen)
	case packet.PubKeyAlgoECDSA:
		return fmt.Sprintf("ECDSA-%d", bitLen)
	case packet.PubKeyAlgoECDH:
		// 255-bit ECDH is Curve25519 in practice.
		if bitLen == 255 {
			return "Curve25519"
		}
		return fmt.Sprintf("ECDH-%d", bitLen)
	case packet.PubKeyAlgoEdDSA, packet.PubKeyAlgoEd25519:
		return "Ed25519"
	case packet.PubKeyAlgoEd448:
		return "Ed448"
	case packet.PubKeyAlgoX25519:
		return "X25519"
	case packet.PubKeyAlgoX448:
		return "X448"
	case packet.PubKeyAlgoDSA:
		return fmt.Sprintf("DSA-%d", bitLen)
	default:
		return fmt.Sprintf("unknown-%d", pub.PubKeyAlgo)
	}
}

func (s *Store) Overwrite(armored string) (string, error) {
	key, err := crypto.NewKeyFromArmored(armored)
	if err != nil {
		return "", fmt.Errorf("keystore: invalid armored key: %w", err)
	}

	fp := key.GetFingerprint()
	if err := s.Delete(fp); err != nil {
		return "", err
	}
	if err := s.write(fp, armored); err != nil {
		return "", err
	}
	return fp, nil
}

func getUID(entity *openpgp.Entity) string {
	if entity == nil {
		return ""
	}
	for _, id := range entity.Identities {
		if id.UserId != nil {
			return id.UserId.Name
		}
	}
	return ""
}
