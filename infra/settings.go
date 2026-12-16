package main

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func optionalSetting(value string) string {
	if strings.EqualFold(value, "none") {
		return ""
	}
	return value
}

// Explicit none clears an old camelCase setting; absent new config preserves it.
func configSetting(c *config.Config, key, legacy string) string {
	value := c.Get(key)
	if value == "" {
		value = c.Get(legacy)
	}
	return optionalSetting(value)
}

// Missing provider config preserves deployments created before the DNS selector.
func dnsProvider(value string) string {
	if value == "" {
		return "route53"
	}
	return value
}

func validateSiteSettings(domain, cert, zone, account, provider string) error {
	if provider != "route53" && provider != "cloudflare" {
		return fmt.Errorf("DNS provider must be route53 or cloudflare")
	}
	if domain == "" {
		if cert != "" || zone != "" {
			return fmt.Errorf("certificate and zone require a website hostname")
		}
		return nil
	}
	if len(domain) > 253 || !strings.Contains(domain, ".") {
		return fmt.Errorf("website hostname must be a full DNS hostname")
	}
	label := regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	for _, part := range strings.Split(domain, ".") {
		if !label.MatchString(part) {
			return fmt.Errorf("invalid website hostname")
		}
	}
	if cert == "auto" {
		if zone == "" && provider == "route53" {
			return fmt.Errorf("automatic TLS for %s requires a public DNS zone ID for %s", domain, provider)
		}
	} else if !regexp.MustCompile(`^arn:aws:acm:us-east-1:` + regexp.QuoteMeta(account) + `:certificate/[A-Za-z0-9-]+$`).MatchString(cert) {
		return fmt.Errorf("for %s, set CloudFront TLS certificate to auto with a public DNS zone ID, or enter an ISSUED us-east-1 ACM certificate ARN in AWS account %s", domain, account)
	}
	if zone != "" {
		if provider == "route53" && !regexp.MustCompile(`^Z[A-Z0-9]+$`).MatchString(zone) {
			return fmt.Errorf("invalid Route53 zone ID")
		}
		if provider == "cloudflare" && !regexp.MustCompile(`^[a-fA-F0-9]{32}$`).MatchString(zone) {
			return fmt.Errorf("invalid Cloudflare zone ID: expected 32 hexadecimal characters")
		}
	}
	return nil
}
