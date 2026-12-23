package keyserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/developaaah/pgp-manager/backend/keystore"
)

const userAgent = "pgp-manager/1.0"

// Windows reports this code, which syscall.ECONNREFUSED does not match.
const wsaConnectionRefused = syscall.Errno(10061)

type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("server returned status %d: %s", e.Code, e.Body)
}

func hasStatus(err error, codes ...int) bool {
	var statusErr *StatusError
	return errors.As(err, &statusErr) && slices.Contains(codes, statusErr.Code)
}

func send(req *http.Request, timeout time.Duration) (body []byte, err error) {
	req.Header.Set("User-Agent", userAgent)

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()

	body, err = io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &StatusError{Code: resp.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	return body, nil
}

func UserMessage(err error) string {
	var statusErr *StatusError
	var netErr net.Error
	var dnsErr *net.DNSError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "server did not respond in time"
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, wsaConnectionRefused):
		return "connection refused by server"
	case errors.As(err, &dnsErr) && dnsErr.IsNotFound:
		return "server not found (DNS)"
	case errors.Is(err, keystore.ErrFingerprintMismatch):
		return keystore.ErrFingerprintMismatch.Error()
	case hasStatus(err, http.StatusNotFound):
		return "key not found on this server"
	case errors.As(err, &statusErr) && statusErr.Code >= http.StatusInternalServerError:
		return "server returned an error"
	default:
		return "could not reach server"
	}
}
