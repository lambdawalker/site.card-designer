package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
)

var (
	diagnosticProject      = regexp.MustCompile(`^[a-z][a-z0-9]*(?:[.-][a-z0-9]+)*$`)
	diagnosticEnvironment  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
	diagnosticDNSLabel     = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	diagnosticCloudflareID = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)
	diagnosticCommit       = regexp.MustCompile(`^[a-f0-9]{40,64}$`)
)

type siteDNSSettings struct {
	Version                                     int
	Domain, DNSProvider, CertificateARN, ZoneID string
}

type dnsDiagnosticReport struct {
	Version                int                 `json:"version"`
	CollectedAt            time.Time           `json:"collected_at"`
	Revision               string              `json:"revision,omitempty"`
	Project                string              `json:"project,omitempty"`
	Environment            string              `json:"environment"`
	Hostname               string              `json:"hostname"`
	SavedHostname          string              `json:"saved_hostname,omitempty"`
	SavedSettings          string              `json:"saved_settings"`
	DNSProvider            string              `json:"dns_provider,omitempty"`
	CertificateMode        string              `json:"certificate_mode"`
	ZoneIDConfigured       bool                `json:"zone_id_configured"`
	CredentialVaultPresent bool                `json:"credential_vault_present"`
	IndexEndpointHost      string              `json:"index_endpoint_host,omitempty"`
	IndexEndpointKind      string              `json:"index_endpoint_kind,omitempty"`
	TokenSource            string              `json:"diagnostic_token_source"`
	Candidates             []dnsZoneDiagnostic `json:"zone_candidates"`
}

type dnsZoneDiagnostic struct {
	Name           string                `json:"name"`
	NSLookup       string                `json:"system_ns_lookup"`
	Nameservers    []string              `json:"nameservers,omitempty"`
	ActiveZones    *cloudflareZoneResult `json:"cloudflare_active_zones,omitempty"`
	ZonesAnyStatus *cloudflareZoneResult `json:"cloudflare_zones_any_status,omitempty"`
}

func diagnoseDNS(ctx context.Context, root string, args []string) error {
	flags := flag.NewFlagSet("diagnose-dns", flag.ContinueOnError)
	project := flags.String("project", "", "Composer deployment name (defaults to this checkout's linked deployment)")
	environment := flags.String("environment", "dev", "Card Designer environment")
	hostname := flags.String("hostname", "", "hostname to check (defaults to the saved hostname)")
	dnsOnly := flags.Bool("dns-only", false, "only collect local settings and DNS nameservers")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected argument. See diagnose-dns --help")
	}
	if *project == "" {
		err := readJSON(filepath.Join(root, ".deploy", "deployment.json"), project)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.New("could not read the checkout's linked deployment. Supply --project")
		}
	}
	if *project != "" && (len(*project) > 120 || !diagnosticProject.MatchString(*project)) {
		return errors.New("invalid Composer deployment name")
	}
	if !diagnosticEnvironment.MatchString(*environment) {
		return errors.New("invalid environment name")
	}

	report := dnsDiagnosticReport{
		Version: 1, CollectedAt: time.Now().UTC(), Project: *project, Environment: *environment,
		CertificateMode: "unknown",
	}
	var settings siteDNSSettings
	report.SavedSettings = "no_project"
	if *project != "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("locate Composer settings: %w", err)
		}
		settings = readDiagnosticSettings(filepath.Join(home, ".infra-composer", *project), &report)
	}
	report.Hostname = report.SavedHostname
	if *hostname != "" {
		report.Hostname = dnsDiagnosticName(*hostname)
	}
	if report.Hostname == "" {
		return errors.New("a custom website hostname is required. Supply --hostname if it is missing from the saved settings")
	}

	token := ""
	report.TokenSource = "skipped"
	if !*dnsOnly && report.DNSProvider != "route53" {
		token, report.TokenSource = diagnosticCloudflareToken()
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	recordDiagnosticRevision(ctx, root, &report)
	client := &http.Client{
		Timeout:       6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for name := report.Hostname; strings.Contains(name, "."); _, name, _ = strings.Cut(name, ".") {
		candidate := dnsZoneDiagnostic{Name: name}
		candidate.NSLookup, candidate.Nameservers = diagnosticNameservers(ctx, name)
		if token != "" {
			active := probeCloudflareZones(ctx, client, cloudflareZonesURL, token, name, "active", settings.ZoneID)
			candidate.ActiveZones = &active
			if active.Status == "ok" && len(active.Matches) == 0 {
				anyStatus := probeCloudflareZones(ctx, client, cloudflareZonesURL, token, name, "", settings.ZoneID)
				candidate.ZonesAnyStatus = &anyStatus
			}
		}
		report.Candidates = append(report.Candidates, candidate)
	}
	path, err := writeDNSDiagnostic(root, report)
	if err != nil {
		return err
	}
	fmt.Printf("Share this diagnostic report: %s\n", path)
	return nil
}

func readDiagnosticSettings(central string, report *dnsDiagnosticReport) siteDNSSettings {
	private := filepath.Join(central, "environments", report.Environment)
	var settings siteDNSSettings
	switch err := readJSON(filepath.Join(private, "designer.json"), &settings); {
	case errors.Is(err, os.ErrNotExist):
		report.SavedSettings = "missing"
	case err != nil || settings.Version != 1:
		report.SavedSettings = "unreadable"
		settings = siteDNSSettings{}
	default:
		report.SavedSettings = "loaded"
		report.SavedHostname = dnsDiagnosticName(settings.Domain)
		switch settings.DNSProvider {
		case "cloudflare", "route53":
			report.DNSProvider = settings.DNSProvider
		}
		switch strings.ToLower(settings.CertificateARN) {
		case "", "none":
			report.CertificateMode = "none"
		case "auto":
			report.CertificateMode = "auto"
		default:
			report.CertificateMode = "supplied_arn"
		}
		report.ZoneIDConfigured = settings.ZoneID != "" && !strings.EqualFold(settings.ZoneID, "none")
	}
	_, err := os.Stat(filepath.Join(private, "credentials.bin"))
	report.CredentialVaultPresent = err == nil
	var index struct{ URL string }
	if readJSON(filepath.Join(central, "shared", "index.json"), &index) == nil {
		if u, err := url.Parse(index.URL); err == nil && u.Scheme == "https" {
			report.IndexEndpointHost = dnsDiagnosticName(u.Hostname())
			if report.IndexEndpointHost != "" {
				report.IndexEndpointKind = "custom"
				if strings.Contains(report.IndexEndpointHost, ".execute-api.") &&
					strings.HasSuffix(report.IndexEndpointHost, ".amazonaws.com") {
					report.IndexEndpointKind = "api_gateway"
				}
			}
		}
	}
	return settings
}

func dnsDiagnosticName(name string) string {
	name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
	if len(name) > 253 || !strings.Contains(name, ".") || net.ParseIP(name) != nil {
		return ""
	}
	for label := range strings.SplitSeq(name, ".") {
		if !diagnosticDNSLabel.MatchString(label) {
			return ""
		}
	}
	return name
}

func diagnosticCloudflareToken() (string, string) {
	if token := strings.TrimSpace(os.Getenv("CLOUDFLARE_API_TOKEN")); token != "" {
		return token, "environment"
	}
	if !term.IsTerminal(os.Stdin.Fd()) {
		return "", "unavailable"
	}
	fmt.Fprint(os.Stderr, "Cloudflare API token used by this environment (hidden, Enter to skip): ")
	raw, err := term.ReadPassword(os.Stdin.Fd())
	fmt.Fprintln(os.Stderr)
	defer clear(raw)
	if err != nil {
		return "", "unavailable"
	}
	if token := strings.TrimSpace(string(raw)); token != "" {
		return token, "prompt"
	}
	return "", "skipped"
}

func diagnosticNameservers(ctx context.Context, name string) (string, []string) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	servers, err := net.DefaultResolver.LookupNS(ctx, name+".")
	if err != nil {
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			return "no_ns_record", nil
		}
		return "lookup_failed", nil
	}
	names := make([]string, 0, len(servers))
	for _, server := range servers {
		if name := dnsDiagnosticName(server.Host); name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return "ok", names
}

func recordDiagnosticRevision(ctx context.Context, root string, report *dnsDiagnosticReport) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "HEAD")
	cmd.Dir = root
	if output, err := cmd.Output(); err == nil {
		if revision := strings.TrimSpace(string(output)); diagnosticCommit.MatchString(revision) {
			report.Revision = revision
		}
	}
}

func writeDNSDiagnostic(root string, report dnsDiagnosticReport) (string, error) {
	dir := filepath.Join(root, ".deploy")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "dns-diagnostic-*.json")
	if err != nil {
		return "", err
	}
	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	encodeErr := encoder.Encode(report)
	if err := errors.Join(encodeErr, f.Close()); err != nil {
		os.Remove(f.Name())
		return "", fmt.Errorf("write DNS diagnostic: %w", err)
	}
	return f.Name(), nil
}
