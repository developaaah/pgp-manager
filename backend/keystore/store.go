package keystore

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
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

var (
	ErrAlreadyExists       = errors.New("key already in keystore")
	ErrManagedByGnuPG      = errors.New("key is managed by GnuPG — use gpg to change, export or delete it")
	ErrFingerprintMismatch = errors.New("the received key does not match the requested one")
)

const gnupgTimeout = 10 * time.Second

// Key is a listed key. Public never contains secret material, so it is available
// without a passphrase.
type Key struct {
	Info   *model.KeyInfo
	Public *crypto.Key
}

type Store struct {
	dir      string
	useGnupg bool
}

func New(cfg *config.Config) (*Store, error) {
	dir, err := StorageDir(cfg)
	if err != nil {
		return nil, fmt.Errorf("keystore: %w", err)
	}
	defaultDir, err := cfg.Dir()
	if err != nil {
		return nil, fmt.Errorf("keystore: %w", err)
	}
	return &Store{
		dir:      dir,
		useGnupg: filepath.Clean(dir) == filepath.Clean(defaultDir),
	}, nil
}

func (s *Store) List() ([]*model.KeyInfo, error) {
	keys, err := s.Keys()
	if err != nil {
		return nil, err
	}
	infos := make([]*model.KeyInfo, len(keys))
	for i, key := range keys {
		infos[i] = key.Info
	}
	return infos, nil
}

// Keys includes the keys of GnuPG's keyring for the default directory.
func (s *Store) Keys() ([]Key, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("keystore: %w", err)
	}

	var keys []Key
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".asc" {
			continue
		}
		parsed, err := readKeyFile(filepath.Join(s.dir, entry.Name()))
		if err != nil {
			slog.Warn("skipping unreadable key file", "file", entry.Name(), "error", err)
			continue
		}
		public, err := publicPart(parsed)
		if err != nil {
			slog.Warn("skipping invalid key file", "file", entry.Name(), "error", err)
			continue
		}
		keys = append(keys, Key{Info: describe(parsed), Public: public})
	}

	if !s.hasGnupg() {
		return keys, nil
	}
	gnupgKeys, err := readGnupgKeys()
	if err != nil {
		slog.Warn("reading the GnuPG keyring failed", "error", err)
	}
	for _, key := range gnupgKeys {
		isListed := slices.ContainsFunc(keys, func(listed Key) bool {
			return listed.Info.Fingerprint == key.Info.Fingerprint
		})
		if !isListed {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

func (s *Store) hasGnupg() bool {
	return s.useGnupg && gnupg.IsAvailable()
}

func readGnupgKeys() ([]Key, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gnupgTimeout)
	defer cancel()

	armored, err := gnupg.ExportPublicKeys(ctx)
	if err != nil {
		return nil, err
	}
	if armored == "" {
		return nil, nil
	}
	entities, err := readAllEntities(armored)
	if err != nil {
		return nil, err
	}
	secretFingerprints, err := gnupg.SecretFingerprints(ctx)
	if err != nil {
		return nil, err
	}

	keys := make([]Key, 0, len(entities))
	for _, entity := range entities {
		public, err := crypto.NewKeyFromEntity(entity)
		if err != nil {
			slog.Warn("skipping invalid GnuPG key", "error", err)
			continue
		}
		info := describe(public)
		info.IsPrivate = secretFingerprints[info.Fingerprint]
		keys = append(keys, Key{Info: info, Public: public})
	}
	return keys, nil
}

func readKeyFile(path string) (*crypto.Key, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("keystore: %w", err)
	}
	return parseKey(string(data))
}

func parseKey(armored string) (*crypto.Key, error) {
	key, err := crypto.NewKeyFromArmored(SanitizeArmored(armored))
	if err != nil {
		return nil, fmt.Errorf("keystore: invalid armored key: %w", err)
	}
	return key, nil
}

func publicPart(key *crypto.Key) (*crypto.Key, error) {
	if !key.IsPrivate() {
		return key, nil
	}
	public, err := key.ToPublic()
	if err != nil {
		return nil, fmt.Errorf("keystore: extract public key: %w", err)
	}
	return public, nil
}

func (s *Store) PublicKey(fingerprint string) (*crypto.Key, error) {
	key, err := readKeyFile(s.keyPath(fingerprint))
	if errors.Is(err, fs.ErrNotExist) && s.hasGnupg() {
		key, err = exportFromGnupg(fingerprint, gnupg.ExportPublicKey)
	}
	if err != nil {
		return nil, err
	}
	return publicPart(key)
}

// PrivateKey returns the key as it is stored, so it may still be locked. GnuPG
// needs the passphrase to hand out its keys.
func (s *Store) PrivateKey(fingerprint, passphrase string) (*crypto.Key, error) {
	key, err := readKeyFile(s.keyPath(fingerprint))
	if errors.Is(err, fs.ErrNotExist) && s.hasGnupg() {
		return exportFromGnupg(fingerprint, func(ctx context.Context, fingerprint string) (string, error) {
			return gnupg.ExportSecretKey(ctx, fingerprint, passphrase)
		})
	}
	return key, err
}

func exportFromGnupg(fingerprint string, export func(ctx context.Context, fingerprint string) (string, error)) (*crypto.Key, error) {
	// Anything else could be read as an option or a search pattern by gpg.
	if _, err := hex.DecodeString(fingerprint); err != nil || fingerprint == "" {
		return nil, fmt.Errorf("keystore: invalid fingerprint %q", fingerprint)
	}
	ctx, cancel := context.WithTimeout(context.Background(), gnupgTimeout)
	defer cancel()

	armored, err := export(ctx, strings.ToUpper(fingerprint))
	if err != nil {
		return nil, fmt.Errorf("keystore: %w", err)
	}
	return parseKey(armored)
}

// Import returns the fingerprint together with ErrAlreadyExists for a known key.
func (s *Store) Import(armored string) (string, error) {
	armored = SanitizeArmored(armored)
	key, err := parseKey(armored)
	if err != nil {
		return "", err
	}
	return s.importKey(key, armored)
}

func (s *Store) importKey(key *crypto.Key, armored string) (string, error) {
	fp := key.GetFingerprint()
	if s.isKnown(key) {
		return fp, ErrAlreadyExists
	}
	if err := s.write(fp, armored); err != nil {
		return "", err
	}
	return fp, nil
}

// isKnown reports false for a private key of which only the public part is stored.
func (s *Store) isKnown(key *crypto.Key) bool {
	stored, err := readKeyFile(s.keyPath(key.GetFingerprint()))
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		slog.Warn("keeping unreadable key file", "fingerprint", key.GetFingerprint(), "error", err)
		return true
	}
	return stored.IsPrivate() || !key.IsPrivate()
}

// ImportMatching imports only the key with the given fingerprint or long key ID,
// so a keyserver cannot smuggle in other keys.
func (s *Store) ImportMatching(armored, keyID string) (string, error) {
	entities, err := readAllEntities(armored)
	if err != nil {
		return "", fmt.Errorf("keystore: %w", err)
	}
	for _, entity := range entities {
		if MatchesKeyID(entity, keyID) {
			return s.importEntity(entity)
		}
	}
	return "", ErrFingerprintMismatch
}

// MatchesKeyID accepts the fingerprint or long key ID of the primary key or of a
// subkey. Short key IDs are rejected, because they are easy to forge.
func MatchesKeyID(entity *openpgp.Entity, keyID string) bool {
	const longKeyIDLength = 16

	keyID = strings.TrimPrefix(strings.ToLower(keyID), "0x")
	if _, err := hex.DecodeString(keyID); err != nil || len(keyID) < longKeyIDLength {
		return false
	}
	matches := func(key *packet.PublicKey) bool {
		return strings.HasSuffix(hex.EncodeToString(key.Fingerprint), keyID)
	}
	return matches(entity.PrimaryKey) || slices.ContainsFunc(entity.Subkeys, func(subkey openpgp.Subkey) bool {
		return matches(subkey.PublicKey)
	})
}

func (s *Store) keyPath(fingerprint string) string {
	return filepath.Join(s.dir, fingerprint+".asc")
}

// write replaces the file atomically, so a failure never costs the stored key.
func (s *Store) write(fingerprint, armored string) (err error) {
	temporary, err := os.CreateTemp(s.dir, fingerprint+".*.tmp")
	if err != nil {
		return fmt.Errorf("keystore: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(temporary.Name()))
		}
	}()

	_, writeErr := temporary.WriteString(armored)
	if err := errors.Join(writeErr, temporary.Sync(), temporary.Close()); err != nil {
		return fmt.Errorf("keystore: %w", err)
	}
	if err := os.Rename(temporary.Name(), s.keyPath(fingerprint)); err != nil {
		return fmt.Errorf("keystore: %w", err)
	}
	return nil
}

func (s *Store) importEntity(entity *openpgp.Entity) (string, error) {
	key, err := crypto.NewKeyFromEntity(entity)
	if err != nil {
		return "", err
	}
	armored, err := key.Armor()
	if err != nil {
		return "", err
	}
	return s.importKey(key, armored)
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
		info := describe(key)
		info.AlreadyExists = s.isKnown(key)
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
	err := os.Remove(s.keyPath(fingerprint))
	if errors.Is(err, fs.ErrNotExist) {
		if s.hasGnupg() {
			return ErrManagedByGnuPG
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("keystore: %w", err)
	}
	return nil
}

// GetArmored only covers the keys in the directory of the store.
func (s *Store) GetArmored(fingerprint string) (string, error) {
	data, err := os.ReadFile(s.keyPath(fingerprint))
	if errors.Is(err, fs.ErrNotExist) && s.hasGnupg() {
		return "", ErrManagedByGnuPG
	}
	if err != nil {
		return "", fmt.Errorf("keystore: %w", err)
	}
	return string(data), nil
}

func describe(key *crypto.Key) *model.KeyInfo {
	info := &model.KeyInfo{
		Fingerprint: key.GetFingerprint(),
		IsPrivate:   key.IsPrivate(),
	}

	entity := key.GetEntity()
	if userID := PrimaryUserID(entity); userID != nil {
		info.PrimaryUID = userID.Name
		info.Email = userID.Email
	}
	info.CreatedAt = new(entity.PrimaryKey.CreationTime)
	info.Subkeys = parseSubkeys(entity)

	now := time.Now().Unix()
	if key.IsRevoked(now) {
		info.Status = "revoked"
	} else if key.IsExpired(now) {
		info.Status = "expired"
	} else {
		info.Status = "valid"
	}

	return info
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
	key, err := parseKey(armored)
	if err != nil {
		return "", err
	}
	fp := key.GetFingerprint()
	if err := s.write(fp, armored); err != nil {
		return "", err
	}
	return fp, nil
}

func getUID(entity *openpgp.Entity) string {
	if userID := PrimaryUserID(entity); userID != nil {
		return userID.Name
	}
	return ""
}

// PrimaryUserID prefers the user ID marked as primary, then the most recently
// signed one. Entity.PrimaryIdentity breaks ties by random map order instead.
func PrimaryUserID(entity *openpgp.Entity) *packet.UserId {
	var primary *packet.UserId
	var primarySignature *packet.Signature
	for _, name := range slices.Sorted(maps.Keys(entity.Identities)) {
		identity := entity.Identities[name]
		signature, err := identity.Verify(time.Time{}, nil)
		if err != nil {
			signature = nil
		}
		if primary == nil || isPreferred(signature, primarySignature) {
			primary, primarySignature = identity.UserId, signature
		}
	}
	return primary
}

func isPreferred(candidate, current *packet.Signature) bool {
	if candidate == nil || current == nil {
		return candidate != nil
	}
	isPrimary := func(signature *packet.Signature) bool {
		return signature.IsPrimaryId != nil && *signature.IsPrimaryId
	}
	if isPrimary(candidate) != isPrimary(current) {
		return isPrimary(candidate)
	}
	return candidate.CreationTime.After(current.CreationTime)
}
