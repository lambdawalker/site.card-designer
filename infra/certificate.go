package main

import (
	"strings"

	"github.com/pulumi/pulumi-aws/sdk/v6/go/aws"
	"github.com/pulumi/pulumi-aws/sdk/v6/go/aws/acm"
	"github.com/pulumi/pulumi-aws/sdk/v6/go/aws/route53"
	"github.com/pulumi/pulumi-cloudflare/sdk/v6/go/cloudflare"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func provisionSiteCertificate(ctx *pulumi.Context, hostname, zoneID, dnsProvider, account string, tags pulumi.StringMap, child pulumi.ResourceOption) (pulumi.StringOutput, error) {
	// CloudFront uses ACM in us-east-1 even when the application runs elsewhere.
	providerArgs := &aws.ProviderArgs{
		Region:            pulumi.String("us-east-1"),
		AllowedAccountIds: pulumi.StringArray{pulumi.String(account)},
	}
	if profile := config.New(ctx, "aws").Get("profile"); profile != "" {
		providerArgs.Profile = pulumi.String(profile)
	}
	east, err := aws.NewProvider(ctx, "site-certificate-us-east-1", providerArgs, child)
	if err != nil {
		return pulumi.StringOutput{}, err
	}
	certificate, err := acm.NewCertificate(ctx, "site-certificate", &acm.CertificateArgs{
		DomainName:       pulumi.String(hostname),
		ValidationMethod: pulumi.String("DNS"),
		Tags:             tags,
	}, child, pulumi.Provider(east))
	if err != nil {
		return pulumi.StringOutput{}, err
	}
	// The certificate has one hostname and therefore one validation record.
	option := certificate.DomainValidationOptions.Index(pulumi.Int(0))
	recordName := option.ResourceRecordName().Elem()
	recordType := option.ResourceRecordType().Elem()
	recordValue := option.ResourceRecordValue().Elem()
	var dnsRecord pulumi.Resource
	if dnsProvider == "cloudflare" {
		dnsRecord, err = cloudflare.NewDnsRecord(ctx, "site-certificate-dns", &cloudflare.DnsRecordArgs{
			ZoneId:  pulumi.String(zoneID),
			Name:    recordName.ApplyT(func(name string) string { return strings.TrimSuffix(name, ".") }).(pulumi.StringOutput),
			Type:    recordType,
			Content: recordValue,
			Ttl:     pulumi.Float64(300),
			Proxied: pulumi.Bool(false),
		}, child)
	} else {
		dnsRecord, err = route53.NewRecord(ctx, "site-certificate-dns", &route53.RecordArgs{
			ZoneId:  pulumi.String(zoneID),
			Name:    recordName,
			Type:    recordType,
			Records: pulumi.StringArray{recordValue},
			Ttl:     pulumi.Int(300),
		}, child)
	}
	if err != nil {
		return pulumi.StringOutput{}, err
	}
	validated, err := acm.NewCertificateValidation(ctx, "site-certificate-validation", &acm.CertificateValidationArgs{
		CertificateArn:        certificate.Arn,
		ValidationRecordFqdns: pulumi.StringArray{recordName},
	}, child, pulumi.Provider(east), pulumi.DependsOn([]pulumi.Resource{dnsRecord}))
	if err != nil {
		return pulumi.StringOutput{}, err
	}
	return validated.CertificateArn, nil
}
