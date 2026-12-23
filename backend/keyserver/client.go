package keyserver

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/developaaah/pgp-manager/backend/model"
)

const (
	searchTimeout    = 6 * time.Second
	searchAllTimeout = 7 * time.Second
	fetchTimeout     = 10 * time.Second
	publishTimeout   = 30 * time.Second
)

var logger = slog.Default().With("component", "keyserver")

// SearchKeyserver looks up fingerprints with op=get, because servers like
// keys.openpgp.org suppress index results for unverified addresses.
func SearchKeyserver(ctx context.Context, baseURL, query string) ([]model.KeyserverResult, error) {
	normalized := normalizeQuery(query)
	logger := logger.With("method", "SearchKeyserver")
	logger.Debug("searching keyserver", "query", normalized)

	if isFingerprintQuery(normalized) {
		armored, err := FetchKey(ctx, baseURL, normalized)
		if hasStatus(err, http.StatusNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		result, err := armoredToResult(armored, normalized)
		if err != nil {
			return nil, fmt.Errorf("keyserver: parse fetched key: %w", err)
		}
		return []model.KeyserverResult{result}, nil
	}

	searchURL, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("keyserver: parse URL: %w", err)
	}
	searchURL = searchURL.ResolveReference(&url.URL{Path: "/pks/lookup"})

	params := url.Values{}
	params.Add("op", "index")
	params.Add("search", normalized)
	params.Add("options", "mr")
	params.Add("fingerprint", "on")
	searchURL.RawQuery = params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, searchURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("keyserver: create request: %w", err)
	}

	body, err := send(req, searchTimeout)
	// HKP servers return 404 when the query matches nothing.
	if hasStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("keyserver: search: %w", err)
	}
	return parseIndexResponse(string(body)), nil
}

func FetchKey(ctx context.Context, baseURL, identifier string) (string, error) {
	identifier = strings.TrimSpace(identifier)

	if strings.HasPrefix(identifier, "0x") || strings.HasPrefix(identifier, "0X") {
		identifier = identifier[2:]
	}
	fp := strings.ToUpper(identifier)

	var searchTerm string
	if len(fp) == 40 && isHex(fp) {
		searchTerm = "0x" + fp
	} else {
		searchTerm = identifier
	}

	baseURL = strings.TrimRight(baseURL, "/")
	endpoint := fmt.Sprintf("%s/pks/lookup?op=get&search=%s&options=mr",
		baseURL, url.QueryEscape(searchTerm))

	logger := logger.With("method", "FetchKey")
	logger.Debug("fetching key", "identifier", identifier, "server", baseURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("keyserver: create request: %w", err)
	}

	armored, err := send(req, fetchTimeout)
	if err != nil {
		return "", fmt.Errorf("keyserver: fetch: %w", err)
	}
	return string(armored), nil
}

// SearchAll only logs server errors, so an empty result does not tell whether the
// key is unknown or no server was reachable.
func SearchAll(ctx context.Context, serverURLs []string, query string) ([]model.KeyserverResult, error) {
	if len(serverURLs) == 0 {
		return nil, fmt.Errorf("keyserver: no servers configured")
	}

	type serverResult struct {
		entries []model.KeyserverResult
		err     error
	}

	ch := make(chan serverResult, len(serverURLs))
	searchCtx, cancel := context.WithTimeout(ctx, searchAllTimeout)
	defer cancel()

	for _, srv := range serverURLs {
		go func() {
			entries, err := SearchKeyserver(searchCtx, srv, query)
			ch <- serverResult{entries, err}
		}()
	}

	seen := make(map[string]bool)
	var combined []model.KeyserverResult

	for range serverURLs {
		r := <-ch
		if r.err != nil {
			logger.Debug("server returned error in auto search", "error", r.err)
			continue
		}
		for _, e := range r.entries {
			if !seen[e.Fingerprint] {
				seen[e.Fingerprint] = true
				combined = append(combined, e)
			}
		}
	}

	return combined, nil
}

// PublishKey tries the VKS endpoint first and falls back to HKP when the server
// does not support it. keys.openpgp.org returns 200 even when email verification
// is still required.
func PublishKey(ctx context.Context, baseURL, armored string) error {
	baseURL = strings.TrimRight(baseURL, "/")
	logger := logger.With("method", "PublishKey")
	logger.Debug("publishing key", "server", baseURL)

	vksBody, err := json.Marshal(map[string]string{"keytext": armored})
	if err != nil {
		return fmt.Errorf("keyserver: encode key: %w", err)
	}
	err = post(ctx, baseURL+"/vks/v1/upload", "application/json", string(vksBody))
	if !hasStatus(err, http.StatusNotFound, http.StatusMethodNotAllowed) {
		return err
	}

	logger.Debug("VKS is not supported, using HKP")
	hkpBody := url.Values{"keytext": {armored}}.Encode()
	return post(ctx, baseURL+"/pks/add", "application/x-www-form-urlencoded", hkpBody)
}

func post(ctx context.Context, endpoint, contentType, body string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("keyserver: create request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)

	if _, err := send(req, publishTimeout); err != nil {
		return fmt.Errorf("keyserver: publish: %w", err)
	}
	return nil
}

// parseIndexResponse reads the machine-readable index of the HKP draft:
//
//	pub:<fingerprint or key ID>:<algorithm>:<length>:<creation>:<expiry>:<flags>
//	uid:<percent-encoded user ID>:<creation>:<expiry>:<flags>
//
// The uid lines belong to the preceding pub line.
func parseIndexResponse(body string) []model.KeyserverResult {
	var results []model.KeyserverResult
	for line := range strings.Lines(body) {
		fields := strings.Split(strings.TrimSpace(line), ":")
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "pub":
			results = append(results, model.KeyserverResult{Fingerprint: fields[1]})
		case "uid":
			if len(results) == 0 || results[len(results)-1].UID != "" {
				continue
			}
			userID, err := url.PathUnescape(fields[1])
			if err != nil {
				userID = fields[1]
			}
			results[len(results)-1].UID = userID
		}
	}
	return results
}

func isHex(s string) bool {
	_, err := hex.DecodeString(s)
	return len(s) == 40 && err == nil
}

// normalizeQuery adds the "0x" prefix that the HKP spec requires for fingerprints.
func normalizeQuery(q string) string {
	q = strings.TrimSpace(q)
	compact := strings.ReplaceAll(q, " ", "")
	if isHex(compact) {
		return "0x" + strings.ToUpper(compact)
	}
	if strings.HasPrefix(compact, "0x") || strings.HasPrefix(compact, "0X") {
		rest := compact[2:]
		if isHex(rest) {
			return "0x" + strings.ToUpper(rest)
		}
	}
	return q
}

func isFingerprintQuery(q string) bool {
	if !strings.HasPrefix(q, "0x") && !strings.HasPrefix(q, "0X") {
		return false
	}
	return isHex(q[2:])
}

func armoredToResult(armored, requestedKeyID string) (model.KeyserverResult, error) {
	key, err := crypto.NewKeyFromArmored(armored)
	if err != nil {
		return model.KeyserverResult{}, err
	}
	entity := key.GetEntity()
	if !keystore.MatchesKeyID(entity, requestedKeyID) {
		return model.KeyserverResult{}, keystore.ErrFingerprintMismatch
	}
	result := model.KeyserverResult{Fingerprint: key.GetFingerprint()}
	if userID := keystore.PrimaryUserID(entity); userID != nil {
		result.UID = userID.Name
		if userID.Email != "" {
			result.UID += " <" + userID.Email + ">"
		}
	}
	return result, nil
}
