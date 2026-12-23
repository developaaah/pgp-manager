package keyserver

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/developaaah/pgp-manager/backend/model"
)

const testFingerprint = "75E1451E529B51E19006CD5E91EC85F1DA9A776D"

func newServer(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

func TestUnknownKeyYieldsNoResults(t *testing.T) {
	serverURL := newServer(t, http.NotFound)

	for _, query := range []string{"alice@example.org", testFingerprint} {
		results, err := SearchKeyserver(context.Background(), serverURL, query)
		if err != nil || len(results) != 0 {
			t.Errorf("search %q = %+v, %v, want no results", query, results, err)
		}
	}
}

func TestPublishFallsBackToHKPOnlyWhenVKSIsUnsupported(t *testing.T) {
	tests := []struct {
		name         string
		vksStatus    int
		wantHKP      bool
		wantAccepted bool
	}{
		{name: "VKS accepts", vksStatus: http.StatusOK, wantHKP: false, wantAccepted: true},
		{name: "VKS not found", vksStatus: http.StatusNotFound, wantHKP: true, wantAccepted: true},
		{name: "VKS method not allowed", vksStatus: http.StatusMethodNotAllowed, wantHKP: true, wantAccepted: true},
		{name: "VKS rejects", vksStatus: http.StatusBadRequest, wantHKP: false, wantAccepted: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			usedHKP := false
			serverURL := newServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/pks/add" {
					usedHKP = true
					return
				}
				w.WriteHeader(tt.vksStatus)
			})

			err := PublishKey(context.Background(), serverURL, "key")

			if (err == nil) != tt.wantAccepted || usedHKP != tt.wantHKP {
				t.Errorf("error = %v, used HKP = %v", err, usedHKP)
			}
		})
	}
}

func TestUserMessage(t *testing.T) {
	respondWith := func(status int) string {
		return newServer(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedURL := "http://" + listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		serverURL string
		timeout   time.Duration
		want      string
	}{
		{name: "not found", serverURL: respondWith(http.StatusNotFound), timeout: time.Minute, want: "key not found on this server"},
		{name: "server error", serverURL: respondWith(http.StatusBadGateway), timeout: time.Minute, want: "server returned an error"},
		{name: "other status", serverURL: respondWith(http.StatusForbidden), timeout: time.Minute, want: "could not reach server"},
		{name: "connection refused", serverURL: closedURL, timeout: time.Minute, want: "connection refused by server"},
		{name: "deadline exceeded", serverURL: respondWith(http.StatusOK), timeout: 0, want: "server did not respond in time"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), tt.timeout)
			defer cancel()

			_, err := FetchKey(ctx, tt.serverURL, testFingerprint)

			if err == nil {
				t.Fatal("expected an error")
			}
			if got := UserMessage(err); got != tt.want {
				t.Errorf("message = %q, want %q (error: %v)", got, tt.want, err)
			}
		})
	}
}

func TestSearchReadsMachineReadableIndex(t *testing.T) {
	const otherFingerprint = "0123456789ABCDEF0123456789ABCDEF01234567"
	serverURL := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("info:1:2\r\n" +
			"pub:" + testFingerprint + ":1:4096:1577836800:1893456000:\r\n" +
			"uid:J%C3%BCrgen %3Cjuergen@example.org%3E:1577836800::\r\n" +
			"uid:second:1577836800::\r\n" +
			"pub:" + otherFingerprint + ":22:256:1577836800::\r\n" +
			"uid:Bob:1577836800::\r\n"))
	})

	results, err := SearchKeyserver(context.Background(), serverURL, "example.org")
	if err != nil {
		t.Fatal(err)
	}

	want := []model.KeyserverResult{
		{Fingerprint: testFingerprint, UID: "Jürgen <juergen@example.org>"},
		{Fingerprint: otherFingerprint, UID: "Bob"},
	}
	if !reflect.DeepEqual(results, want) {
		t.Errorf("results = %+v, want %+v", results, want)
	}
}

func TestPublishSendsTheFormatOfEachEndpoint(t *testing.T) {
	for _, vksSupported := range []bool{true, false} {
		var uploaded string
		serverURL := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/pks/add":
				uploaded = r.FormValue("keytext")
			case !vksSupported:
				w.WriteHeader(http.StatusNotFound)
			case r.Header.Get("Content-Type") != "application/json":
				w.WriteHeader(http.StatusBadRequest)
			default:
				var request struct {
					Keytext string `json:"keytext"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					w.WriteHeader(http.StatusBadRequest)
				}
				uploaded = request.Keytext
			}
		})

		if err := PublishKey(context.Background(), serverURL, "armored key"); err != nil || uploaded != "armored key" {
			t.Errorf("VKS supported = %v: error = %v, uploaded = %q", vksSupported, err, uploaded)
		}
	}
}
