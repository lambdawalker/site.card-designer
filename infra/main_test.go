package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type cloudMocks struct {
	sync.Mutex
	inputs          map[string]resource.PropertyMap
	resources       map[string]pulumi.MockResourceArgs
	cloudflareZones map[string][]string
}

func (m *cloudMocks) NewResource(a pulumi.MockResourceArgs) (string, resource.PropertyMap, error) {
	m.Lock()
	defer m.Unlock()
	m.inputs[a.Name] = a.Inputs
	m.resources[a.Name] = a
	out := a.Inputs.Copy()
	for k, v := range map[string]string{"arn": "arn:aws:mock::123456789012:" + a.Name, "name": a.Name, "bucket": a.Name, "domainName": "example.cloudfront.net", "bucketRegionalDomainName": "example.s3.amazonaws.com", "apiEndpoint": "https://example.execute-api.us-east-1.amazonaws.com", "executionArn": "arn:aws:execute-api:us-east-1:123456789012:example", "invokeArn": "arn:aws:lambda:us-east-1:123456789012:function:example", "hostedZoneId": "ZTEST"} {
		if _, ok := out[resource.PropertyKey(k)]; !ok {
			out[resource.PropertyKey(k)] = resource.NewStringProperty(v)
		}
	}
	if a.Name == "site-certificate" {
		out["domainValidationOptions"] = resource.NewPropertyMapFromMap(map[string]any{
			"options": []any{map[string]any{
				"domainName":          "cards.example.com",
				"resourceRecordName":  "_token.cards.example.com.",
				"resourceRecordType":  "CNAME",
				"resourceRecordValue": "_value.acm-validations.aws.",
			}},
		})["options"]
	}
	return a.Name + "-id", out, nil
}
func (m *cloudMocks) Call(a pulumi.MockCallArgs) (resource.PropertyMap, error) {
	switch a.Token {
	case "aws:route53/getZones:getZones":
		return resource.NewPropertyMapFromMap(map[string]any{"ids": []string{"ZPRIVATE", "ZPUBLIC"}}), nil
	case "aws:route53/getZone:getZone":
		id := a.Args["zoneId"].StringValue()
		name := "example.com."
		if id == "ZPRIVATE" {
			name = "cards.example.com."
		}
		return resource.NewPropertyMapFromMap(map[string]any{"zoneId": id, "name": name, "privateZone": id == "ZPRIVATE"}), nil
	}
	if a.Token == "cloudflare:index/getZones:getZones" {
		if m.cloudflareZones == nil || a.Args["status"].StringValue() != "active" {
			return nil, fmt.Errorf("unexpected Cloudflare zone lookup: %v", a.Args)
		}
		name := a.Args["name"].StringValue()
		zones := []any{}
		for _, id := range m.cloudflareZones[name] {
			zones = append(zones, map[string]any{"name": name, "id": id, "status": "active"})
		}
		return resource.NewPropertyMapFromMap(map[string]any{"results": zones}), nil
	}
	if strings.Contains(a.Token, "getRegion") {
		return resource.NewPropertyMapFromMap(map[string]interface{}{"name": "us-east-1", "description": "test", "endpoint": "amazonaws.com"}), nil
	}
	return resource.NewPropertyMapFromMap(map[string]interface{}{"accountId": "123456789012", "arn": "arn:aws:iam::123456789012:role/test", "userId": "test"}), nil
}
func (m *cloudMocks) MethodCall(a pulumi.MockCallArgs) (resource.PropertyMap, error) {
	return nil, fmt.Errorf("unexpected resource method call: %s", a.Token)
}

func TestComposerDomainWithWebsiteOverride(t *testing.T) {
	const cloudflareZoneID = "023e105f4ecef8ad9ca31a8372d0c353"
	for _, tc := range []struct{ name, provider, override, wantHost, wantZone string }{
		{"composer Cloudflare", "cloudflare", "", "dev.cards.example.com", cloudflareZoneID},
		{"composer Route 53", "route53", "", "dev.cards.example.com", "ZPUBLIC"},
		{"website override", "cloudflare", "site.example.net", "site.example.net", "ZEXPLICIT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := map[string]string{
				"deploymentHostname": "dev.cards.example.com", "deploymentDomain": "cards.example.com",
				"deploymentDNSProvider": tc.provider,
			}
			if tc.override != "" {
				cfg["domain"] = tc.override
				cfg["dnsprovider"] = "route53"
				cfg["zoneid"] = "ZEXPLICIT"
				cfg["certificatearn"] = "auto"
			}
			m := runMockInfrastructure(t, cfg, map[string][]string{"example.com": {cloudflareZoneID}})
			for _, name := range []string{"site-certificate-dns", "site-dns"} {
				if m.inputs[name]["zoneId"].StringValue() != tc.wantZone {
					t.Fatalf("%s did not use zone %s", name, tc.wantZone)
				}
			}
			if m.inputs["site-dns"]["name"].StringValue() != tc.wantHost ||
				m.inputs["site-certificate"]["domainName"].StringValue() != tc.wantHost {
				t.Fatalf("DNS and certificate must use hostname %s", tc.wantHost)
			}
		})
	}
}

func TestInfrastructureAuthAndCacheContracts(t *testing.T) {
	runMockInfrastructure(t, nil, nil)
}

func TestArtifactDescriptionsCoverWebsiteResources(t *testing.T) {
	raw, err := os.ReadFile("../deploy.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct{ ArtifactDescriptions map[string]string }
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	// Automatic TLS includes the optional domain records and certificate provider.
	m := runMockInfrastructure(t, map[string]string{
		"domain": "cards.example.com", "certificatearn": "auto",
		"zoneid": "ZABC123", "dnsprovider": "route53",
	}, nil)
	for name, resource := range m.resources {
		if resource.TypeToken == "pulumi:pulumi:Stack" {
			continue
		}
		if manifest.ArtifactDescriptions[name] == "" {
			t.Errorf("missing purpose for %s", name)
		}
	}
	for _, rule := range []string{"asset-*", "asset-renderer.html", "asset-assets/vector*", "asset-assets/template-worker-*"} {
		if manifest.ArtifactDescriptions[rule] == "" {
			t.Errorf("missing website asset description for %s", rule)
		}
	}
}

func TestNamedDeploymentWithDotsUsesStackNameForAWSResources(t *testing.T) {
	m := runMockInfrastructure(t, map[string]string{"deploymentProject": "site.card-designer-otter"}, nil)
	if name := m.inputs["handler"]["name"].StringValue(); name != "test" {
		t.Fatalf("Lambda name = %q, want the DNS-safe stack name", name)
	}
	if domain := m.inputs["login"]["domain"].StringValue(); domain != "test-123456789012" {
		t.Fatalf("Cognito domain = %q, want the DNS-safe stack and account", domain)
	}
}

func runMockInfrastructure(t *testing.T, extraConfig map[string]string, cloudflareZones map[string][]string) *cloudMocks {
	t.Helper()
	dir := t.TempDir()
	for _, p := range []string{"infra", "backend", "web/dist", "dist/deploy"} {
		if e := os.MkdirAll(filepath.Join(dir, p), 0700); e != nil {
			t.Fatal(e)
		}
	}
	f, e := os.Create(filepath.Join(dir, "dist/deploy/lambda.zip"))
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	entry, _ := z.Create("bootstrap")
	entry.Write([]byte("test"))
	z.Close()
	f.Close()
	os.WriteFile(filepath.Join(dir, "web/dist/index.html"), []byte("test"), 0600)
	t.Chdir(filepath.Join(dir, "infra"))
	m := &cloudMocks{inputs: map[string]resource.PropertyMap{}, resources: map[string]pulumi.MockResourceArgs{}, cloudflareZones: cloudflareZones}
	e = pulumi.RunErr(run, pulumi.WithMocks("card-designer", "test", m), func(i *pulumi.RunInfo) {
		i.Config = map[string]string{"card-designer:deploymentProject": "designer", "card-designer:deploymentEnvironment": "test", "card-designer:archive": "../dist/deploy/lambda.zip", "card-designer:domain": "none", "card-designer:certificatearn": "none", "card-designer:zoneid": "none"}
		for key, value := range extraConfig {
			i.Config["card-designer:"+key] = value
		}
	})
	if e != nil {
		t.Fatal(e)
	}
	checkApplicationGroup(t, m.resources)
	table := m.inputs["tokens"]
	if table["hashKey"].StringValue() != "token_hash" {
		t.Fatal("token lookup key mismatch")
	}
	index := table["globalSecondaryIndexes"].ArrayValue()[0].ObjectValue()
	if index["name"].StringValue() != "owner-index" || index["hashKey"].StringValue() != "owner" {
		t.Fatal("token owner index mismatch")
	}
	client := m.inputs["browser"]
	if client["generateSecret"].BoolValue() {
		t.Fatal("browser must use a public PKCE client")
	}
	if client["allowedOauthFlows"].ArrayValue()[0].StringValue() != "code" {
		t.Fatal("only authorization code flow allowed")
	}
	dist := m.inputs["site"]
	foundAPI, foundWorker := false, false
	for _, b := range dist["orderedCacheBehaviors"].ArrayValue() {
		v := b.ObjectValue()
		switch v["pathPattern"].StringValue() {
		case "/api/*":
			foundAPI = true
			if v["cachePolicyId"].StringValue() != "4135ea2d-6df8-44a3-9df3-4b5a84be39ad" || v["originRequestPolicyId"].StringValue() != "b689b0a8-53d0-40ab-baf2-68738e2966ac" {
				t.Fatal("API caching/Authorization forwarding mismatch")
			}
		case "/assets/template-worker-*":
			foundWorker = true
			if v["responseHeadersPolicyId"].StringValue() == "" {
				t.Fatal("missing worker CSP")
			}
		}
	}
	if !foundAPI || !foundWorker {
		t.Fatal("missing protected CloudFront behaviors")
	}
	for _, key := range []string{"web-private", "data-private"} {
		p := m.inputs[key]
		for _, field := range []resource.PropertyKey{"blockPublicAcls", "blockPublicPolicy", "ignorePublicAcls", "restrictPublicBuckets"} {
			if !p[field].BoolValue() {
				t.Fatalf("%s lacks %s", key, field)
			}
		}
	}
	env := m.inputs["handler"]["environment"].ObjectValue()["variables"].ObjectValue()
	for _, key := range []resource.PropertyKey{"DATA_BUCKET", "TOKEN_TABLE", "COGNITO_CLIENT_ID", "COGNITO_USER_POOL_ID", "COGNITO_DOMAIN", "REDIRECT_URI", "LOGOUT_URI"} {
		if env[key].StringValue() == "" {
			t.Fatalf("missing runtime config %s", key)
		}
	}
	return m
}

func checkApplicationGroup(t *testing.T, resources map[string]pulumi.MockResourceArgs) {
	t.Helper()
	group := resources["card-designer"]
	parent := group.RegisterRPC.GetParent()
	if group.TypeToken != applicationType || group.RegisterRPC.GetCustom() ||
		(parent != "" && !strings.Contains(parent, "::pulumi:pulumi:Stack::")) {
		t.Fatal("missing top-level Card Designer component")
	}
	groupURN := "urn:pulumi:test::card-designer::" + applicationType + "::card-designer"
	for name, resource := range resources {
		if name == "card-designer" || strings.HasPrefix(resource.TypeToken, "pulumi:") {
			continue
		}
		rpc := resource.RegisterRPC
		if rpc.GetParent() != groupURN {
			t.Errorf("%s is outside Card Designer: %s", name, rpc.GetParent())
		}
		var formerRoot bool
		for _, alias := range rpc.GetAliases() {
			spec := alias.GetSpec()
			if spec.GetNoParent() && spec.GetName() == "" && spec.GetType() == "" {
				formerRoot = true
				break
			}
		}
		if !formerRoot {
			t.Errorf("%s lacks an alias for its former stack-root identity", name)
		}
	}
}

func TestDNSRecords(t *testing.T) {
	for _, tc := range []struct{ name, provider, zone, domain, typ string }{
		{name: "generated"},
		{name: "generated-cloudflare", provider: "cloudflare"},
		{"legacy-route53", "", "ZABC123", "cards.example.com", "aws:route53/record:Record"},
		{"route53", "route53", "ZABC123", "cards.example.com", "aws:route53/record:Record"},
		{"cloudflare", "cloudflare", "023e105f4ecef8ad9ca31a8372d0c353", "cards.example.com", "cloudflare:index/dnsRecord:DnsRecord"},
		{name: "manual-cloudflare", provider: "cloudflare", domain: "cards.example.com"},
		{name: "manual-route53", provider: "route53", domain: "cards.example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := map[string]string{"dnsprovider": tc.provider}
			if tc.domain != "" {
				cfg["domain"] = tc.domain
				cfg["certificatearn"] = "arn:aws:acm:us-east-1:123456789012:certificate/abc-123"
				cfg["zoneid"] = tc.zone
			}
			if tc.name == "legacy-route53" {
				cfg["zoneid"], cfg["zoneId"] = "", tc.zone
			}
			m := runMockInfrastructure(t, cfg, nil)
			viewer := m.inputs["site"]["viewerCertificate"].ObjectValue()
			if _, managed := m.resources["site-certificate"]; managed {
				t.Fatal("an explicit certificate ARN or generated URL must not provision a certificate")
			}
			if tc.domain == "" {
				if !viewer["cloudfrontDefaultCertificate"].BoolValue() {
					t.Fatal("the generated URL must use the default CloudFront certificate")
				}
			} else if viewer["acmCertificateArn"].StringValue() != cfg["certificatearn"] {
				t.Fatal("CloudFront must use the supplied ACM ARN")
			}
			if typ := m.resources["site-dns"].TypeToken; typ != tc.typ {
				t.Fatalf("DNS type = %q, want %q", typ, tc.typ)
			}
			if tc.typ == "" {
				return
			}
			dns := m.inputs["site-dns"]
			if dns["name"].StringValue() != tc.domain || dns["zoneId"].StringValue() != tc.zone {
				t.Fatal("DNS target mismatch", dns)
			}
			if tc.provider == "cloudflare" {
				if dns["type"].StringValue() != "CNAME" || dns["content"].StringValue() != "example.cloudfront.net" || dns["proxied"].BoolValue() || dns["ttl"].NumberValue() != 300 {
					t.Fatal("Cloudflare must point DNS-only to CloudFront", dns)
				}
			} else if dns["type"].StringValue() != "A" || dns["aliases"].ArrayValue()[0].ObjectValue()["name"].StringValue() != "example.cloudfront.net" {
				t.Fatal("Route 53 alias changed", dns)
			}
		})
	}
}

func TestAutomaticSiteCertificate(t *testing.T) {
	const cloudflareZoneID = "023e105f4ecef8ad9ca31a8372d0c353"
	for _, tc := range []struct{ name, provider, zone, recordType string }{
		{"route53", "route53", "ZABC123", "aws:route53/record:Record"},
		{"cloudflare explicit zone", "cloudflare", cloudflareZoneID, "cloudflare:index/dnsRecord:DnsRecord"},
		{"cloudflare zone lookup", "cloudflare", "none", "cloudflare:index/dnsRecord:DnsRecord"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantZone := tc.zone
			var cloudflareZones map[string][]string
			if tc.zone == "none" {
				cloudflareZones = map[string][]string{"example.com": {cloudflareZoneID}}
				wantZone = cloudflareZoneID
			}
			m := runMockInfrastructure(t, map[string]string{
				"domain": "cards.example.com", "certificatearn": "auto", "zoneid": tc.zone, "dnsprovider": tc.provider,
			}, cloudflareZones)
			provider := m.inputs["site-certificate-us-east-1"]
			if provider["region"].StringValue() != "us-east-1" ||
				provider["allowedAccountIds"].ArrayValue()[0].StringValue() != "123456789012" {
				t.Fatal("CloudFront certificate must be created in us-east-1 in the deployment account")
			}
			cert := m.inputs["site-certificate"]
			if cert["domainName"].StringValue() != "cards.example.com" || cert["validationMethod"].StringValue() != "DNS" {
				t.Fatal("certificate must use DNS validation for the website hostname")
			}
			record := m.inputs["site-certificate-dns"]
			if m.resources["site-certificate-dns"].TypeToken != tc.recordType ||
				record["zoneId"].StringValue() != wantZone || record["type"].StringValue() != "CNAME" {
				t.Fatal("validation record must use the configured DNS zone")
			}
			if tc.provider == "cloudflare" {
				if record["name"].StringValue() != "_token.cards.example.com" ||
					record["content"].StringValue() != "_value.acm-validations.aws." || record["proxied"].BoolValue() {
					t.Fatal("Cloudflare validation record must be DNS-only")
				}
			} else if record["name"].StringValue() != "_token.cards.example.com." ||
				record["records"].ArrayValue()[0].StringValue() != "_value.acm-validations.aws." {
				t.Fatal("Route 53 validation must publish the ACM CNAME")
			}
			validation := m.resources["site-certificate-validation"]
			if !hasDependency(validation.RegisterRPC.GetDependencies(), "site-certificate-dns") {
				t.Fatal("certificate validation must wait for the DNS record")
			}
			viewerDeps := m.resources["site"].RegisterRPC.GetPropertyDependencies()["viewerCertificate"].GetUrns()
			viewer := m.inputs["site"]["viewerCertificate"].ObjectValue()
			if !hasDependency(viewerDeps, "site-certificate-validation") ||
				viewer["acmCertificateArn"].StringValue() != "arn:aws:mock::123456789012:site-certificate" {
				t.Fatal("CloudFront must wait for the issued ACM certificate")
			}
			if m.resources["site-dns"].TypeToken != tc.recordType || m.inputs["site-dns"]["zoneId"].StringValue() != wantZone {
				t.Fatal("the custom hostname must still point to CloudFront")
			}
		})
	}
}

func TestFindCloudflareZone(t *testing.T) {
	for _, tc := range []struct {
		name                string
		zones               map[string][]string
		wantZone, wantError string
	}{
		{"closest match", map[string][]string{"cards.example.com": {"child"}, "example.com": {"parent"}}, "child", ""},
		{"no accessible zone", map[string][]string{}, "", "no active Cloudflare zone"},
		{"ambiguous zone", map[string][]string{"example.com": {"first", "second"}}, "", "multiple active Cloudflare zones"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &cloudMocks{inputs: map[string]resource.PropertyMap{}, resources: map[string]pulumi.MockResourceArgs{}, cloudflareZones: tc.zones}
			err := pulumi.RunErr(func(ctx *pulumi.Context) error {
				zone, err := findCloudflareZone(ctx, "data.cards.example.com")
				if err == nil && zone != tc.wantZone {
					return fmt.Errorf("resolved zone %q, want %q", zone, tc.wantZone)
				}
				return err
			}, pulumi.WithMocks("card-designer", "test", m))
			if tc.wantError == "" && err != nil || tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("lookup error = %v, want %q", err, tc.wantError)
			}
		})
	}
}

func hasDependency(urns []string, name string) bool {
	for _, urn := range urns {
		if strings.HasSuffix(urn, "::"+name) {
			return true
		}
	}
	return false
}
