package pihole

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/st0o0/forseti/internal/logging"
)

type Client struct {
	baseURL        string
	password       string
	httpClient     *http.Client
	sid            string
	OnReauth       func()
	GravityTimeout time.Duration
	// Log receives per-request debug output. The session pool sets it to a
	// logger carrying the target name; it defaults to component=pihole.
	Log *slog.Logger
}

func NewClient(baseURL, password string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		password: password,
		httpClient: &http.Client{
			Timeout: timeout,
		},
		Log: logging.Component("pihole"),
	}
}

type APIError struct {
	StatusCode int
	// Message holds the raw response body (or a fixed text for synthetic
	// errors); it is matched by IsGravityCorrupted/IsTransient.
	Message string
	Key     string
	Hint    string
	// Detail is the parsed error message when the body was Pi-hole JSON.
	Detail string
}

// maxErrorBody bounds how much of a non-JSON response body is rendered.
const maxErrorBody = 200

// Error renders the parsed key and message for Pi-hole JSON errors, and a
// truncated, single-line body otherwise (e.g. an HTML page from a proxy).
func (e *APIError) Error() string {
	if e.Key != "" {
		msg := e.Detail
		if msg == "" {
			msg = e.Hint
		}
		return fmt.Sprintf("pihole api: %d %s: %s", e.StatusCode, e.Key, msg)
	}
	body := strings.Join(strings.Fields(e.Message), " ")
	if len(body) > maxErrorBody {
		body = body[:maxErrorBody] + "..."
	}
	return fmt.Sprintf("pihole api: %d %s", e.StatusCode, body)
}

func parseAPIError(statusCode int, body []byte) *APIError {
	ae := &APIError{StatusCode: statusCode, Message: string(body)}
	var parsed struct {
		Error struct {
			Key     string `json:"key"`
			Message string `json:"message"`
			Hint    string `json:"hint"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error.Key != "" {
		ae.Key = parsed.Error.Key
		ae.Hint = parsed.Error.Hint
		ae.Detail = parsed.Error.Message
	}
	return ae
}

func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

func IsGravityCorrupted(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		if strings.Contains(apiErr.Hint, "no such table") {
			return true
		}
		return strings.Contains(apiErr.Message, "no such table")
	}
	return false
}

func IsTransient(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		if apiErr.StatusCode == http.StatusServiceUnavailable {
			return true
		}
		if apiErr.StatusCode == http.StatusBadRequest &&
			(apiErr.Key == "database_error" ||
				strings.Contains(apiErr.Message, "database_error") ||
				strings.Contains(apiErr.Message, "Database not available")) {
			return true
		}
		return false
	}

	var opErr *net.OpError
	if errors.As(err, &opErr) {
		if errors.Is(opErr.Err, syscall.ECONNREFUSED) || errors.Is(opErr.Err, syscall.ECONNRESET) {
			return true
		}
	}

	return false
}

// Auth

type authResponse struct {
	Session struct {
		SID string `json:"sid"`
	} `json:"session"`
}

func (c *Client) Login() error {
	c.Log.Debug("authenticating")
	body := map[string]string{"password": c.password}
	var resp authResponse
	if err := c.doJSON(http.MethodPost, "/api/auth", body, &resp); err != nil {
		return fmt.Errorf("login: %w", err)
	}
	c.sid = resp.Session.SID
	c.Log.Debug("authenticated")
	return nil
}

func (c *Client) HasSession() bool {
	return c.sid != ""
}

func (c *Client) Close() error {
	if c.sid == "" {
		return nil
	}
	req, err := http.NewRequest(http.MethodDelete, c.baseURL+"/api/auth", nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-FTL-SID", c.sid)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.sid = ""
		return err
	}
	resp.Body.Close()
	c.sid = ""
	return nil
}

// API types

type APIList struct {
	ID      int    `json:"id"`
	Address string `json:"address"`
	Comment string `json:"comment"`
	Enabled bool   `json:"enabled"`
	Groups  []int  `json:"groups"`
}

type APIDomain struct {
	ID      int    `json:"id"`
	Domain  string `json:"domain"`
	Type    string `json:"type"`
	Kind    string `json:"kind"`
	Comment string `json:"comment"`
	Enabled bool   `json:"enabled"`
	Groups  []int  `json:"groups"`
}

type APIGroup struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Comment string `json:"comment"`
	Enabled bool   `json:"enabled"`
}

type APIClient struct {
	ID      int    `json:"id"`
	Client  string `json:"client"`
	Comment string `json:"comment"`
	Groups  []int  `json:"groups"`
}

type APIDNSRecord struct {
	IP     string
	Domain string
}

type APICNAMERecord struct {
	Domain string `json:"domain"`
	Target string `json:"target"`
}

type Stats struct {
	QueriesTotal      int
	BlockedTotal      int
	BlockedPercentage float64
	DomainsBlocked    int
	GravityLastUpdate int64
	Forwarded         int
	Cached            int
	UniqueDomains     int
	Frequency         float64
	ClientsActive     int
	ClientsTotal      int
	QueryTypes        map[string]int
	QueryStatus       map[string]int
	ReplyTypes        map[string]int
}

func (s *Stats) UnmarshalJSON(data []byte) error {
	var raw struct {
		Queries struct {
			Total          int                `json:"total"`
			Blocked        int                `json:"blocked"`
			PercentBlocked float64            `json:"percent_blocked"`
			Forwarded      int                `json:"forwarded"`
			Cached         int                `json:"cached"`
			UniqueDomains  int                `json:"unique_domains"`
			Frequency      float64            `json:"frequency"`
			Types          map[string]float64 `json:"types"`
			Status         map[string]float64 `json:"status"`
			Replies        map[string]float64 `json:"replies"`
		} `json:"queries"`
		Clients struct {
			Active int `json:"active"`
			Total  int `json:"total"`
		} `json:"clients"`
		Gravity struct {
			DomainsBeingBlocked int   `json:"domains_being_blocked"`
			LastUpdate          int64 `json:"last_update"`
		} `json:"gravity"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	s.QueriesTotal = raw.Queries.Total
	s.BlockedTotal = raw.Queries.Blocked
	s.BlockedPercentage = raw.Queries.PercentBlocked
	s.Forwarded = raw.Queries.Forwarded
	s.Cached = raw.Queries.Cached
	s.UniqueDomains = raw.Queries.UniqueDomains
	s.Frequency = raw.Queries.Frequency
	s.ClientsActive = raw.Clients.Active
	s.ClientsTotal = raw.Clients.Total
	s.DomainsBlocked = raw.Gravity.DomainsBeingBlocked
	s.GravityLastUpdate = raw.Gravity.LastUpdate

	s.QueryTypes = toIntMap(raw.Queries.Types)
	s.QueryStatus = toIntMap(raw.Queries.Status)
	s.ReplyTypes = toIntMap(raw.Queries.Replies)
	return nil
}

func toIntMap(m map[string]float64) map[string]int {
	if m == nil {
		return nil
	}
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = int(v)
	}
	return out
}

type UpstreamStats struct {
	IP               string
	Name             string
	Port             int
	Count            int
	ResponseTime     float64
	ResponseVariance float64
}

// Top stats types

type TopEntry struct {
	Name  string
	Count int
}

type TopDomains struct {
	TopQueries []TopEntry
	TopBlocked []TopEntry
}

type TopClients struct {
	TopClients []TopEntry
}

type HistoryEntry struct {
	Timestamp int64
	Total     int
	Blocked   int
}

type SystemInfo struct {
	CPU         float64
	Memory      float64
	Temperature float64
	HasTemp     bool
	Load1       float64
	Load5       float64
	Load15      float64
}

// Adlists

func (c *Client) ListAdlists() ([]APIList, error) {
	var resp struct {
		Lists []APIList `json:"lists"`
	}
	if err := c.doJSON(http.MethodGet, "/api/lists?type=block", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Lists, nil
}

func (c *Client) CreateAdlist(address, comment string, enabled bool, groups []int) (*APIList, error) {
	body := map[string]any{
		"address": address,
		"comment": comment,
		"enabled": enabled,
		"groups":  withoutDefault(groups),
	}
	var resp struct {
		Lists []APIList `json:"lists"`
	}
	if err := c.doJSON(http.MethodPost, "/api/lists?type=block", body, &resp); err != nil {
		return nil, err
	}
	if len(resp.Lists) > 0 {
		return &resp.Lists[0], nil
	}
	return &APIList{Address: address}, nil
}

func (c *Client) DeleteAdlists(addresses []string) error {
	items := make([]map[string]string, len(addresses))
	for i, addr := range addresses {
		items[i] = map[string]string{"item": addr}
	}
	err := c.doJSON(http.MethodPost, "/api/lists:batchDelete?type=block", items, nil)
	if !IsNotFound(err) {
		return err
	}
	c.Log.Debug("batchDelete returned 404, trying individual deletes", "count", len(addresses))
	for _, addr := range addresses {
		if err := c.DeleteAdlist(addr); err != nil && !IsNotFound(err) {
			return err
		}
	}
	return nil
}

func (c *Client) DeleteAdlist(address string) error {
	return c.doJSON(http.MethodDelete, "/api/lists/"+url.PathEscape(address)+"?type=block", nil, nil)
}

// Allowlists

func (c *Client) ListAllowlists() ([]APIList, error) {
	var resp struct {
		Lists []APIList `json:"lists"`
	}
	if err := c.doJSON(http.MethodGet, "/api/lists?type=allow", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Lists, nil
}

func (c *Client) CreateAllowlist(address, comment string, enabled bool, groups []int) (*APIList, error) {
	body := map[string]any{
		"address": address,
		"comment": comment,
		"enabled": enabled,
		"groups":  withoutDefault(groups),
	}
	var resp struct {
		Lists []APIList `json:"lists"`
	}
	if err := c.doJSON(http.MethodPost, "/api/lists?type=allow", body, &resp); err != nil {
		return nil, err
	}
	if len(resp.Lists) > 0 {
		return &resp.Lists[0], nil
	}
	return &APIList{Address: address}, nil
}

func (c *Client) DeleteAllowlists(addresses []string) error {
	items := make([]map[string]string, len(addresses))
	for i, addr := range addresses {
		items[i] = map[string]string{"item": addr}
	}
	err := c.doJSON(http.MethodPost, "/api/lists:batchDelete?type=allow", items, nil)
	if !IsNotFound(err) {
		return err
	}
	c.Log.Debug("batchDelete returned 404, trying individual deletes", "count", len(addresses))
	for _, addr := range addresses {
		if err := c.DeleteAllowlist(addr); err != nil && !IsNotFound(err) {
			return err
		}
	}
	return nil
}

func (c *Client) DeleteAllowlist(address string) error {
	return c.doJSON(http.MethodDelete, "/api/lists/"+url.PathEscape(address)+"?type=allow", nil, nil)
}

func (c *Client) UpdateAllowlist(address string, comment string, groups []int) error {
	body := map[string]any{"comment": comment, "groups": groups}
	path := "/api/lists/" + url.PathEscape(address) + "?type=allow"
	return c.doJSON(http.MethodPut, path, body, nil)
}

// Domains

func (c *Client) ListDomains(domType, kind string) ([]APIDomain, error) {
	var resp struct {
		Domains []APIDomain `json:"domains"`
	}
	path := fmt.Sprintf("/api/domains/%s/%s", domType, kind)
	if err := c.doJSON(http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Domains, nil
}

func (c *Client) CreateDomain(domType, kind, domain, comment string, enabled bool, groups []int) (*APIDomain, error) {
	body := map[string]any{
		"domain":  domain,
		"comment": comment,
		"enabled": enabled,
		"groups":  withoutDefault(groups),
	}
	path := fmt.Sprintf("/api/domains/%s/%s", domType, kind)
	var resp struct {
		Domain APIDomain `json:"domain"`
	}
	if err := c.doJSON(http.MethodPost, path, body, &resp); err != nil {
		return nil, err
	}
	return &resp.Domain, nil
}

func (c *Client) DeleteDomains(domType, kind string, domains []string) error {
	items := make([]map[string]string, len(domains))
	for i, d := range domains {
		items[i] = map[string]string{"item": d, "type": domType, "kind": kind}
	}
	return c.doJSON(http.MethodPost, "/api/domains:batchDelete", items, nil)
}

// Groups

func (c *Client) ListGroups() ([]APIGroup, error) {
	var resp struct {
		Groups []APIGroup `json:"groups"`
	}
	if err := c.doJSON(http.MethodGet, "/api/groups", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Groups, nil
}

func (c *Client) CreateGroup(name, comment string, enabled bool) (*APIGroup, error) {
	body := map[string]any{
		"name":    name,
		"comment": comment,
		"enabled": enabled,
	}
	var resp struct {
		Group APIGroup `json:"group"`
	}
	if err := c.doJSON(http.MethodPost, "/api/groups", body, &resp); err != nil {
		return nil, err
	}
	return &resp.Group, nil
}

func (c *Client) DeleteGroups(names []string) error {
	items := make([]map[string]string, len(names))
	for i, n := range names {
		items[i] = map[string]string{"item": n}
	}
	return c.doJSON(http.MethodPost, "/api/groups:batchDelete", items, nil)
}

// Clients

func (c *Client) ListClients() ([]APIClient, error) {
	var resp struct {
		Clients []APIClient `json:"clients"`
	}
	if err := c.doJSON(http.MethodGet, "/api/clients", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Clients, nil
}

func (c *Client) CreateClient(ip, comment string, groups []int) (*APIClient, error) {
	body := map[string]any{
		"client":  ip,
		"comment": comment,
		"groups":  withoutDefault(groups),
	}
	var resp struct {
		Client APIClient `json:"client"`
	}
	if err := c.doJSON(http.MethodPost, "/api/clients", body, &resp); err != nil {
		return nil, err
	}
	return &resp.Client, nil
}

func (c *Client) DeleteClients(ips []string) error {
	items := make([]map[string]string, len(ips))
	for i, ip := range ips {
		items[i] = map[string]string{"item": ip}
	}
	return c.doJSON(http.MethodPost, "/api/clients:batchDelete", items, nil)
}

func (c *Client) UpdateAdlist(address string, comment string, groups []int) error {
	body := map[string]any{"comment": comment, "groups": groups}
	path := "/api/lists/" + url.PathEscape(address) + "?type=block"
	return c.doJSON(http.MethodPut, path, body, nil)
}

func (c *Client) UpdateClient(ip string, comment string, groups []int) error {
	body := map[string]any{"comment": comment, "groups": groups}
	path := "/api/clients/" + url.PathEscape(ip)
	return c.doJSON(http.MethodPut, path, body, nil)
}

func (c *Client) UpdateDomain(domType, kind, domain string, comment string, groups []int) error {
	body := map[string]any{"comment": comment, "groups": groups}
	path := fmt.Sprintf("/api/domains/%s/%s/%s", domType, kind, url.PathEscape(domain))
	return c.doJSON(http.MethodPut, path, body, nil)
}

// Local DNS

func (c *Client) ListDNSRecords() ([]APIDNSRecord, error) {
	var resp struct {
		Config struct {
			DNS struct {
				Hosts []string `json:"hosts"`
			} `json:"dns"`
		} `json:"config"`
	}
	if err := c.doJSON(http.MethodGet, "/api/config/dns/hosts", nil, &resp); err != nil {
		return nil, err
	}
	var records []APIDNSRecord
	for _, entry := range resp.Config.DNS.Hosts {
		parts := strings.SplitN(entry, " ", 2)
		if len(parts) == 2 {
			records = append(records, APIDNSRecord{IP: parts[0], Domain: parts[1]})
		}
	}
	return records, nil
}

func (c *Client) AddDNSRecord(ip, domain string) error {
	entry := url.PathEscape(ip + " " + domain)
	return c.doJSON(http.MethodPut, "/api/config/dns/hosts/"+entry, nil, nil)
}

func (c *Client) DeleteDNSRecord(ip, domain string) error {
	entry := url.PathEscape(ip + " " + domain)
	return c.doJSON(http.MethodDelete, "/api/config/dns/hosts/"+entry, nil, nil)
}

func (c *Client) ListCNAMERecords() ([]APICNAMERecord, error) {
	var resp struct {
		Config struct {
			DNS struct {
				CNAMERecords []string `json:"cnameRecords"`
			} `json:"dns"`
		} `json:"config"`
	}
	if err := c.doJSON(http.MethodGet, "/api/config/dns/cnameRecords", nil, &resp); err != nil {
		return nil, err
	}
	var records []APICNAMERecord
	for _, entry := range resp.Config.DNS.CNAMERecords {
		parts := strings.SplitN(entry, ",", 2)
		if len(parts) == 2 {
			records = append(records, APICNAMERecord{Domain: parts[0], Target: parts[1]})
		}
	}
	return records, nil
}

func (c *Client) AddCNAMERecord(domain, target string) error {
	entry := url.PathEscape(domain + "," + target)
	return c.doJSON(http.MethodPut, "/api/config/dns/cnameRecords/"+entry, nil, nil)
}

func (c *Client) DeleteCNAMERecord(domain, target string) error {
	entry := url.PathEscape(domain + "," + target)
	return c.doJSON(http.MethodDelete, "/api/config/dns/cnameRecords/"+entry, nil, nil)
}

// DHCP

type APIDHCPLease struct {
	IP       string `json:"ip"`
	Hostname string `json:"name"`
	MAC      string `json:"hwaddr"`
	Expires  int64  `json:"expires"`
}

func (c *Client) GetDHCPLeases() ([]APIDHCPLease, error) {
	var resp struct {
		Leases []APIDHCPLease `json:"leases"`
	}
	if err := c.doJSON(http.MethodGet, "/api/dhcp/leases", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Leases, nil
}

// Stats

func (c *Client) GetStats() (*Stats, error) {
	var stats Stats
	if err := c.doJSON(http.MethodGet, "/api/stats/summary", nil, &stats); err != nil {
		return nil, err
	}
	return &stats, nil
}

func (c *Client) GetUpstreams() ([]UpstreamStats, error) {
	var resp struct {
		Upstreams []struct {
			IP         string `json:"ip"`
			Name       string `json:"name"`
			Port       int    `json:"port"`
			Count      int    `json:"count"`
			Statistics struct {
				Response float64 `json:"response"`
				Variance float64 `json:"variance"`
			} `json:"statistics"`
		} `json:"upstreams"`
	}
	if err := c.doJSON(http.MethodGet, "/api/stats/upstreams", nil, &resp); err != nil {
		return nil, err
	}
	out := make([]UpstreamStats, len(resp.Upstreams))
	for i, u := range resp.Upstreams {
		out[i] = UpstreamStats{
			IP:               u.IP,
			Name:             u.Name,
			Port:             u.Port,
			Count:            u.Count,
			ResponseTime:     u.Statistics.Response,
			ResponseVariance: u.Statistics.Variance,
		}
	}
	return out, nil
}

// BlockedQueryStatuses lists the Pi-hole v6 query status values that
// represent a blocked query, mirroring the "Blocked" grouping used by
// Pi-hole's own query log UI.
var BlockedQueryStatuses = []string{
	"GRAVITY",
	"REGEX",
	"DENYLIST",
	"EXTERNAL_BLOCKED_IP",
	"EXTERNAL_BLOCKED_NULL",
	"EXTERNAL_BLOCKED_NXRA",
	"GRAVITY_CNAME",
	"REGEX_CNAME",
	"DENYLIST_CNAME",
}

type QueryRecord struct {
	Time   float64 `json:"time"`
	Domain string  `json:"domain"`
	Status string  `json:"status"`
}

type QueryHistoryOptions struct {
	From     time.Time
	Until    time.Time
	Statuses []string
	// Domain restricts results to an exact domain match. Pi-hole's /api/queries
	// domain filter treats this as a pattern, so callers needing an exact match
	// must still compare the returned records' Domain field themselves.
	Domain string
	// Length caps the number of returned records. Use a small value (e.g. 1)
	// for cheap existence checks.
	Length int
}

// GetQueries retrieves query history from Pi-hole v6's /api/queries endpoint,
// optionally bounded by a time range and filtered by status or domain.
func (c *Client) GetQueries(opts QueryHistoryOptions) ([]QueryRecord, error) {
	query := url.Values{}
	if !opts.From.IsZero() {
		query.Set("from", fmt.Sprintf("%d", opts.From.Unix()))
	}
	if !opts.Until.IsZero() {
		query.Set("until", fmt.Sprintf("%d", opts.Until.Unix()))
	}
	// Pi-hole v6's /api/queries takes repeated "status" params for an OR
	// filter (status=A&status=B); a comma-joined value is rejected as invalid.
	for _, status := range opts.Statuses {
		query.Add("status", status)
	}
	if opts.Domain != "" {
		query.Set("domain", opts.Domain)
	}
	if opts.Length > 0 {
		query.Set("length", fmt.Sprintf("%d", opts.Length))
	}

	path := "/api/queries"
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}

	var resp struct {
		Queries []QueryRecord `json:"queries"`
	}
	if err := c.doJSON(http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Queries, nil
}

func (c *Client) GetBlockingStatus() (bool, error) {
	var resp struct {
		Blocking string `json:"blocking"`
	}
	if err := c.doJSON(http.MethodGet, "/api/dns/blocking", nil, &resp); err != nil {
		return false, err
	}
	return resp.Blocking == "enabled", nil
}

// Top stats

func (c *Client) GetTopDomains(count int) (*TopDomains, error) {
	path := fmt.Sprintf("/api/stats/top_domains?count=%d", count)
	var resp struct {
		TopDomains []struct {
			Domain string `json:"domain"`
			Count  int    `json:"count"`
		} `json:"top_domains"`
		BlockedDomains []struct {
			Domain string `json:"domain"`
			Count  int    `json:"count"`
		} `json:"blocked_domains"`
	}
	if err := c.doJSON(http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	result := &TopDomains{
		TopQueries: make([]TopEntry, len(resp.TopDomains)),
		TopBlocked: make([]TopEntry, len(resp.BlockedDomains)),
	}
	for i, d := range resp.TopDomains {
		result.TopQueries[i] = TopEntry{Name: d.Domain, Count: d.Count}
	}
	for i, d := range resp.BlockedDomains {
		result.TopBlocked[i] = TopEntry{Name: d.Domain, Count: d.Count}
	}
	return result, nil
}

func (c *Client) GetTopClients(count int) (*TopClients, error) {
	path := fmt.Sprintf("/api/stats/top_clients?count=%d", count)
	var resp struct {
		TopClients []struct {
			Name  string `json:"name"`
			IP    string `json:"ip"`
			Count int    `json:"count"`
		} `json:"top_clients"`
	}
	if err := c.doJSON(http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	result := &TopClients{
		TopClients: make([]TopEntry, len(resp.TopClients)),
	}
	for i, c := range resp.TopClients {
		name := c.Name
		if name == "" {
			name = c.IP
		}
		result.TopClients[i] = TopEntry{Name: name, Count: c.Count}
	}
	return result, nil
}

func (c *Client) GetHistory() ([]HistoryEntry, error) {
	var resp struct {
		History []struct {
			Timestamp int64 `json:"timestamp"`
			Total     int   `json:"total"`
			Blocked   int   `json:"blocked"`
		} `json:"history"`
	}
	if err := c.doJSON(http.MethodGet, "/api/history", nil, &resp); err != nil {
		return nil, err
	}
	entries := make([]HistoryEntry, len(resp.History))
	for i, h := range resp.History {
		entries[i] = HistoryEntry{
			Timestamp: h.Timestamp,
			Total:     h.Total,
			Blocked:   h.Blocked,
		}
	}
	return entries, nil
}

func (c *Client) GetSystemInfo() (*SystemInfo, error) {
	var resp struct {
		System struct {
			Memory struct {
				RAM struct {
					PercentUsed float64 `json:"%used"`
				} `json:"ram"`
			} `json:"memory"`
			CPU struct {
				PercentCPU float64 `json:"%cpu"`
				Load       struct {
					Raw []float64 `json:"raw"`
				} `json:"load"`
			} `json:"cpu"`
			Sensors *struct {
				CPUTemp float64 `json:"cpu_temp"`
			} `json:"sensors"`
		} `json:"system"`
	}
	if err := c.doJSON(http.MethodGet, "/api/info/system", nil, &resp); err != nil {
		return nil, err
	}
	info := &SystemInfo{
		CPU:    resp.System.CPU.PercentCPU,
		Memory: resp.System.Memory.RAM.PercentUsed,
	}
	if resp.System.Sensors != nil && resp.System.Sensors.CPUTemp > 0 {
		info.Temperature = resp.System.Sensors.CPUTemp
		info.HasTemp = true
	}
	if len(resp.System.CPU.Load.Raw) >= 3 {
		info.Load1 = resp.System.CPU.Load.Raw[0]
		info.Load5 = resp.System.CPU.Load.Raw[1]
		info.Load15 = resp.System.CPU.Load.Raw[2]
	}
	return info, nil
}

// Config

func (c *Client) GetConfig() (map[string]any, error) {
	var resp struct {
		Config map[string]any `json:"config"`
	}
	if err := c.doJSON(http.MethodGet, "/api/config", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Config, nil
}

func (c *Client) PatchConfig(path string, value any) error {
	parts := strings.Split(path, "/")
	body := value
	for i := len(parts) - 1; i >= 0; i-- {
		body = map[string]any{parts[i]: body}
	}
	return c.doJSON(http.MethodPatch, "/api/config", map[string]any{"config": body}, nil)
}

// Readiness

func (c *Client) WaitForReady(maxWait time.Duration, interval time.Duration) error {
	deadline := time.Now().Add(maxWait)
	for {
		req, err := http.NewRequest(http.MethodGet, c.baseURL+"/api/info/login", nil)
		if err != nil {
			return fmt.Errorf("wait ready: %w", err)
		}
		resp, err := c.httpClient.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 500 {
				return nil
			}
		}
		if time.Now().After(deadline) {
			if err != nil {
				return fmt.Errorf("wait ready: timeout after %s: %w", maxWait, err)
			}
			return fmt.Errorf("wait ready: timeout after %s: status %d", maxWait, resp.StatusCode)
		}
		time.Sleep(interval)
	}
}

type FTLInfo struct {
	Database struct {
		Gravity     int `json:"gravity"`
		Groups      int `json:"groups"`
		Lists       int `json:"lists"`
		Clients     int `json:"clients"`
		Antigravity int `json:"antigravity"`
	} `json:"database"`
	PID    int     `json:"pid"`
	Uptime float64 `json:"uptime"`
}

func (c *Client) GetFTLInfo() (*FTLInfo, error) {
	var resp struct {
		FTL FTLInfo `json:"ftl"`
	}
	if err := c.doJSON(http.MethodGet, "/api/info/ftl", nil, &resp); err != nil {
		return nil, err
	}
	return &resp.FTL, nil
}

func (c *Client) CheckReadiness() error {
	info, err := c.GetFTLInfo()
	if err != nil {
		return fmt.Errorf("readiness check: %w", err)
	}
	if info.PID == 0 {
		return fmt.Errorf("readiness check: FTL not started (pid=0)")
	}
	return nil
}

func (c *Client) CheckAlive() error {
	req, err := http.NewRequest(http.MethodGet, c.baseURL+"/api/info/login", nil)
	if err != nil {
		return fmt.Errorf("alive check: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("alive check: %w", err)
	}
	resp.Body.Close()
	return nil
}

// Actions

func (c *Client) TriggerGravity() error {
	timeout := c.GravityTimeout
	if timeout == 0 {
		timeout = 5 * time.Minute
	}

	gravityClient := &http.Client{Timeout: timeout}

	doGravity := func() (int, error) {
		req, err := http.NewRequest(http.MethodPost, c.baseURL+"/api/action/gravity", nil)
		if err != nil {
			return 0, fmt.Errorf("gravity request: %w", err)
		}
		if c.sid != "" {
			req.Header.Set("X-FTL-SID", c.sid)
		}
		resp, err := gravityClient.Do(req)
		if err != nil {
			return 0, fmt.Errorf("gravity: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			body, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, parseAPIError(resp.StatusCode, body)
		}
		return resp.StatusCode, nil
	}

	status, err := doGravity()
	if err != nil && status == http.StatusUnauthorized {
		if c.password == "" {
			return err
		}
		c.Log.Debug("session expired during gravity, re-authenticating")
		if loginErr := c.Login(); loginErr != nil {
			return fmt.Errorf("gravity re-auth failed: %w", loginErr)
		}
		if c.OnReauth != nil {
			c.OnReauth()
		}
		_, err = doGravity()
	}
	return err
}

// Internal helpers

func (c *Client) doRequest(method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequest(method, c.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	if c.sid != "" {
		req.Header.Set("X-FTL-SID", c.sid)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.httpClient.Do(req)
}

func (c *Client) doJSON(method, path string, reqBody any, respTarget any) error {
	resp, err := c.doJSONLogged(method, path, reqBody, respTarget)
	if err != nil {
		return err
	}

	if resp != http.StatusUnauthorized {
		return nil
	}

	if c.password == "" || path == "/api/auth" {
		return &APIError{StatusCode: http.StatusUnauthorized, Message: "unauthorized"}
	}

	c.Log.Debug("session expired, re-authenticating")
	if loginErr := c.Login(); loginErr != nil {
		return fmt.Errorf("re-auth failed: %w", loginErr)
	}
	if c.OnReauth != nil {
		c.OnReauth()
	}
	resp, err = c.doJSONLogged(method, path, reqBody, respTarget)
	if err != nil {
		return err
	}
	if resp == http.StatusUnauthorized {
		return &APIError{StatusCode: resp, Message: "unauthorized after re-auth"}
	}

	return nil
}

// doJSONLogged runs doJSONOnce and logs the request at debug level with the
// response status and duration.
func (c *Client) doJSONLogged(method, path string, reqBody any, respTarget any) (int, error) {
	start := time.Now()
	status, err := c.doJSONOnce(method, path, reqBody, respTarget)
	if c.Log.Enabled(context.Background(), slog.LevelDebug) {
		attrs := []any{"method", method, "path", path, "status", status, "duration", time.Since(start).Round(time.Millisecond)}
		if err != nil {
			attrs = append(attrs, "error", err)
		}
		c.Log.Debug("api request", attrs...)
	}
	return status, err
}

func (c *Client) doJSONOnce(method, path string, reqBody any, respTarget any) (statusCode int, _ error) {
	var bodyReader io.Reader
	if reqBody != nil {
		data, err := json.Marshal(reqBody)
		if err != nil {
			return 0, fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(data)
	}

	resp, err := c.doRequest(method, path, bodyReader)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	respData, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode == http.StatusUnauthorized {
		return http.StatusUnauthorized, nil
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, parseAPIError(resp.StatusCode, respData)
	}

	if respTarget != nil && len(respData) > 0 {
		if err := json.Unmarshal(respData, respTarget); err != nil {
			return resp.StatusCode, fmt.Errorf("decode response: %w", err)
		}
	}

	return resp.StatusCode, nil
}

// Pi-hole auto-assigns new entries to group 0 (Default) on creation.
// Including 0 in a POST causes a UNIQUE constraint violation.
// PUT (update) replaces the full group list, so 0 must be included there.
func withoutDefault(groups []int) []int {
	out := make([]int, 0, len(groups))
	for _, g := range groups {
		if g != 0 {
			out = append(out, g)
		}
	}
	return out
}
