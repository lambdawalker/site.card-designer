package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const cloudflareZonesURL = "https://api.cloudflare.com/client/v4/zones"

type cloudflareZoneResult struct {
	Status      string                `json:"status"`
	HTTPStatus  int                   `json:"http_status,omitempty"`
	ErrorCodes  []int                 `json:"cloudflare_error_codes,omitempty"`
	Matches     []cloudflareZoneMatch `json:"matches,omitempty"`
	MoreResults bool                  `json:"more_results,omitempty"`
}

type cloudflareZoneMatch struct {
	Status           string `json:"zone_status"`
	IsConfiguredZone bool   `json:"matches_configured_zone,omitempty"`
}

func probeCloudflareZones(ctx context.Context, client *http.Client, zonesURL, token, name, status, configuredZoneID string) cloudflareZoneResult {
	query := url.Values{"name": {name}, "per_page": {"50"}}
	if status != "" {
		query.Set("status", status)
	}
	result := cloudflareZoneResult{Status: "request_failed"}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, zonesURL+"?"+query.Encode(), nil)
	if err != nil {
		return result
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return result
	}
	defer resp.Body.Close()
	result.HTTPStatus = resp.StatusCode
	var payload struct {
		Success    bool
		Errors     []struct{ Code int }
		Result     []struct{ ID, Name, Status string }
		ResultInfo struct {
			TotalPages int `json:"total_pages"`
		} `json:"result_info"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		result.Status = "unreadable_response"
		return result
	}
	for _, item := range payload.Errors {
		result.ErrorCodes = append(result.ErrorCodes, item.Code)
	}
	if resp.StatusCode != http.StatusOK || !payload.Success {
		result.Status = "api_error"
		return result
	}
	result.Status = "ok"
	result.MoreResults = payload.ResultInfo.TotalPages > 1
	for _, zone := range payload.Result {
		if dnsDiagnosticName(zone.Name) != name || !diagnosticCloudflareID.MatchString(zone.ID) {
			continue
		}
		match := cloudflareZoneMatch{IsConfiguredZone: strings.EqualFold(zone.ID, configuredZoneID)}
		switch zone.Status {
		case "active", "pending", "initializing", "moved", "deleted", "deactivated", "read only":
			match.Status = zone.Status
		default:
			match.Status = "unknown"
		}
		result.Matches = append(result.Matches, match)
	}
	return result
}
