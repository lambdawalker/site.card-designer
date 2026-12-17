package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiagnosticCloudflareLookupReportsOnlyMatchingZones(t *testing.T) {
	const token = "test-cloudflare-token"
	const zoneID = "0123456789abcdef0123456789abcdef"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+token ||
			r.URL.Query().Get("name") != "example.com" || r.URL.Query().Get("status") != "active" {
			t.Error("lookup must send a read-only, filtered request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprintf(w, `{"success":true,"result":[
			{"id":%q,"name":"example.com","status":"active","account":{"id":"private-account"}},
			{"id":%q,"name":"unrelated.example","status":"active"}
		]}`, zoneID, zoneID)
	}))
	defer server.Close()

	got := probeCloudflareZones(t.Context(), server.Client(), server.URL, token, "example.com", "active", zoneID)
	if got.Status != "ok" || got.HTTPStatus != http.StatusOK ||
		len(got.Matches) != 1 || got.Matches[0] != (cloudflareZoneMatch{Status: "active", IsConfiguredZone: true}) {
		t.Fatalf("unexpected lookup result %+v", got)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{token, zoneID, "private-account", "unrelated.example"} {
		if strings.Contains(string(encoded), private) {
			t.Fatal("lookup result includes private or unrelated data")
		}
	}
}

func TestDiagnosticCloudflareFailureKeepsErrorCode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"success":false,"errors":[{"code":10000,"message":"private-response-text"}]}`)
	}))
	defer server.Close()

	got := probeCloudflareZones(t.Context(), server.Client(), server.URL, "token", "example.com", "", "")
	if got.Status != "api_error" || got.HTTPStatus != http.StatusForbidden ||
		len(got.ErrorCodes) != 1 || got.ErrorCodes[0] != 10000 {
		t.Fatalf("unexpected lookup error %+v", got)
	}
}

func TestDNSDiagnosticReadsLinkedDeploymentWithoutCredentialContents(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	project := "site.card-designer-sparrow"
	central := filepath.Join(home, ".infra-composer", project)
	for _, file := range []struct{ path, contents string }{
		{filepath.Join(root, ".deploy", "deployment.json"), `"site.card-designer-sparrow"`},
		{filepath.Join(central, "environments", "dev", "designer.json"),
			`{"Version":1,"Domain":"data.cards.example.com","DNSProvider":"cloudflare","CertificateARN":"arn:private-certificate","ZoneID":"private-zone"}`},
		{filepath.Join(central, "environments", "dev", "credentials.bin"), `private-vault-token`},
		{filepath.Join(central, "shared", "index.json"),
			`{"URL":"https://index.execute-api.us-east-1.amazonaws.com/v1/environments?private-token","Account":"private-account"}`},
	} {
		if err := os.MkdirAll(filepath.Dir(file.path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file.path, []byte(file.contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // Collect local data with DNS disabled in the fixture.
	if err := diagnoseDNS(ctx, root, []string{"--dns-only"}); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, ".deploy", "dns-diagnostic-*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one report, got %v, %v", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"private-vault-token", "private-token", "private-account", "private-certificate", "private-zone"} {
		if strings.Contains(string(data), private) {
			t.Fatal("diagnostic report includes private data")
		}
	}
	var report dnsDiagnosticReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.Project != project || report.Hostname != "data.cards.example.com" ||
		report.SavedSettings != "loaded" || report.CertificateMode != "supplied_arn" ||
		!report.CredentialVaultPresent || !report.ZoneIDConfigured ||
		report.IndexEndpointKind != "api_gateway" || report.TokenSource != "skipped" {
		t.Fatalf("unexpected diagnostic metadata %+v", report)
	}
	if len(report.Candidates) != 3 || report.Candidates[2].Name != "example.com" {
		t.Fatalf("diagnostic must check the same hostname suffixes as preview: %+v", report.Candidates)
	}
}
