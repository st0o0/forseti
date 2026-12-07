package config

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTestConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "forseti.yml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadFullConfig(t *testing.T) {
	t.Setenv("TEST_PASSWORD", "secret123")

	cfg := `
metrics:
  port: 8080
  path: /prom
  scrape_interval: 1m

targets:
  - name: pihole-router
    url: http://192.168.1.1:80
    password: ${TEST_PASSWORD}

reconcile:
  interval: 5m
  marker: "[managed]"
  gravity_on_change: false

groups:
  - name: default
    comment: "Default group"
  - name: kids
    comment: "Kids group"

adlists:
  - url: https://example.com/list.txt
    comment: "Test list"
    groups: [default]

deny:
  - domain: ads.example.com

allow:
  - domain: safe.example.com

local_dns:
  - domain: nas.lan
    ip: 192.168.1.50

clients:
  - match: 192.168.1.0/24
    comment: "LAN"
    groups: [default, kids]
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if c.Metrics.Port != 8080 {
		t.Errorf("Metrics.Port = %d, want 8080", c.Metrics.Port)
	}
	if c.Metrics.Path != "/prom" {
		t.Errorf("Metrics.Path = %q, want /prom", c.Metrics.Path)
	}
	if c.Metrics.ScrapeInterval.Duration != time.Minute {
		t.Errorf("ScrapeInterval = %v, want 1m", c.Metrics.ScrapeInterval.Duration)
	}
	if len(c.Targets) != 1 {
		t.Fatalf("len(Targets) = %d, want 1", len(c.Targets))
	}
	if c.Targets[0].Password != "secret123" {
		t.Errorf("Target password = %q, want secret123", c.Targets[0].Password)
	}
	if c.Reconcile.Marker != "[managed]" {
		t.Errorf("Marker = %q, want [managed]", c.Reconcile.Marker)
	}
	if *c.Reconcile.GravityOnChange != false {
		t.Error("GravityOnChange = true, want false")
	}
	if len(c.Groups) != 2 {
		t.Errorf("len(Groups) = %d, want 2", len(c.Groups))
	}
	if len(c.Adlists) != 1 {
		t.Errorf("len(Adlists) = %d, want 1", len(c.Adlists))
	}
	if len(c.Deny) != 1 {
		t.Errorf("len(Deny) = %d, want 1", len(c.Deny))
	}
	if len(c.Allow) != 1 {
		t.Errorf("len(Allow) = %d, want 1", len(c.Allow))
	}
	if len(c.LocalDNS) != 1 {
		t.Errorf("len(LocalDNS) = %d, want 1", len(c.LocalDNS))
	}
	if len(c.Clients) != 1 {
		t.Errorf("len(Clients) = %d, want 1", len(c.Clients))
	}
}

func TestLoadMinimalConfig(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: pihole
    url: http://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if len(c.Targets) != 1 {
		t.Errorf("len(Targets) = %d, want 1", len(c.Targets))
	}
	if len(c.Adlists) != 0 {
		t.Errorf("len(Adlists) = %d, want 0", len(c.Adlists))
	}
}

func TestEnvVarExpansion(t *testing.T) {
	t.Setenv("MY_PASS", "hunter2")

	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: ${MY_PASS}
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if c.Targets[0].Password != "hunter2" {
		t.Errorf("password = %q, want hunter2", c.Targets[0].Password)
	}
}

func TestEnvVarUndefined(t *testing.T) {
	t.Parallel()
	os.Unsetenv("DEFINITELY_NOT_SET_12345")

	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: ${DEFINITELY_NOT_SET_12345}
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for undefined env var")
	}
	if !strings.Contains(err.Error(), "DEFINITELY_NOT_SET_12345") {
		t.Errorf("error should mention var name, got: %v", err)
	}
}

func TestDurationParsing(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
reconcile:
  interval: 5m
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if c.Reconcile.Interval.Duration != 5*time.Minute {
		t.Errorf("interval = %v, want 5m", c.Reconcile.Interval.Duration)
	}
}

func TestDurationDecodeError(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
reconcile:
  interval:
    - not
    - a
    - string
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for non-string duration")
	}
}

func TestDurationInvalid(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
reconcile:
  interval: banana
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid duration")
	}
}

func TestValidationInvalidURL(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: not-a-url
    password: test
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid URL")
	}
	if !strings.Contains(err.Error(), "invalid URL") {
		t.Errorf("error should mention invalid URL, got: %v", err)
	}
}

func TestValidationFTPURL(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: ftp://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for ftp URL")
	}
	if !strings.Contains(err.Error(), "invalid URL") {
		t.Errorf("error should mention invalid URL, got: %v", err)
	}
}

func TestValidationURLNoHost(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://
    password: test
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for URL with no host")
	}
}

func TestValidationInvalidDomain(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
deny:
  - domain: "not a domain!"
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid domain")
	}
	if !strings.Contains(err.Error(), "invalid domain") {
		t.Errorf("error should mention invalid domain, got: %v", err)
	}
}

func TestValidationInvalidCIDR(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
clients:
  - match: "not-a-cidr"
    groups: []
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid CIDR")
	}
	if !strings.Contains(err.Error(), "invalid IP or CIDR") {
		t.Errorf("error should mention invalid CIDR, got: %v", err)
	}
}

func TestValidationMissingGroupReference(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
groups:
  - name: real-group
adlists:
  - url: https://example.com/list.txt
    groups: [nonexistent]
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing group reference")
	}
	if !strings.Contains(err.Error(), "undefined group") {
		t.Errorf("error should mention undefined group, got: %v", err)
	}
}

func TestValidationDuplicateAdlistURL(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
adlists:
  - url: https://example.com/list.txt
  - url: https://example.com/list.txt
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for duplicate adlist URL")
	}
	if !strings.Contains(err.Error(), "duplicate adlist URL") {
		t.Errorf("error should mention duplicate, got: %v", err)
	}
}

func TestValidationDuplicateDenyDomain(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
deny:
  - domain: ads.example.com
  - domain: ads.example.com
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for duplicate deny domain")
	}
	if !strings.Contains(err.Error(), "duplicate domain") {
		t.Errorf("error should mention duplicate domain, got: %v", err)
	}
}

func TestValidationDuplicateGroupName(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
groups:
  - name: same
  - name: same
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for duplicate group name")
	}
	if !strings.Contains(err.Error(), "duplicate group name") {
		t.Errorf("error should mention duplicate group, got: %v", err)
	}
}

func TestDefaults(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if c.Metrics.Port != 9099 {
		t.Errorf("default port = %d, want 9099", c.Metrics.Port)
	}
	if c.Metrics.Path != "/metrics" {
		t.Errorf("default path = %q, want /metrics", c.Metrics.Path)
	}
	if c.Metrics.ScrapeInterval.Duration != 30*time.Second {
		t.Errorf("default scrape_interval = %v, want 30s", c.Metrics.ScrapeInterval.Duration)
	}
	if c.Reconcile.Marker != "[forseti]" {
		t.Errorf("default marker = %q, want [forseti]", c.Reconcile.Marker)
	}
	if *c.Reconcile.GravityOnChange != true {
		t.Error("default gravity_on_change = false, want true")
	}
}

func TestValidationNoTargets(t *testing.T) {
	t.Parallel()
	cfg := `
groups:
  - name: test
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for no targets")
	}
	if !strings.Contains(err.Error(), "at least one target") {
		t.Errorf("error should mention targets required, got: %v", err)
	}
}

func TestValidationInvalidMode(t *testing.T) {
	t.Parallel()
	cfg := `
mode: banana
targets:
  - name: test
    url: http://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid mode")
	}
	if !strings.Contains(err.Error(), "mode must be") {
		t.Errorf("error should mention mode, got: %v", err)
	}
}

func TestValidationMissingTargetName(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - url: http://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing target name")
	}
	if !strings.Contains(err.Error(), "name is required") {
		t.Errorf("error should mention name, got: %v", err)
	}
}

func TestValidationMissingTargetURL(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    password: test
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing target URL")
	}
	if !strings.Contains(err.Error(), "url is required") {
		t.Errorf("error should mention url, got: %v", err)
	}
}

func TestValidationMissingTargetPassword(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing password")
	}
	if !strings.Contains(err.Error(), "password is required") {
		t.Errorf("error should mention password, got: %v", err)
	}
}

func TestValidationGravityScheduleFields(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
    gravity:
      schedule: "1 2 3"
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid gravity schedule fields")
	}
	if !strings.Contains(err.Error(), "gravity schedule must have 5 fields") {
		t.Errorf("error should mention 5 fields, got: %v", err)
	}
}

func TestValidationSyncModeRequiresRole(t *testing.T) {
	t.Parallel()
	cfg := `
mode: sync
targets:
  - name: primary
    url: http://localhost:80
    password: test
    role: primary
  - name: replica
    url: http://localhost:81
    password: test
sync:
  primary: primary
  resources: [adlists]
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing role on replica")
	}
	if !strings.Contains(err.Error(), "role is required") {
		t.Errorf("error should mention role, got: %v", err)
	}
}

func TestValidationSyncModeInvalidRole(t *testing.T) {
	t.Parallel()
	cfg := `
mode: sync
targets:
  - name: primary
    url: http://localhost:80
    password: test
    role: primary
  - name: replica
    url: http://localhost:81
    password: test
    role: backup
sync:
  primary: primary
  resources: [adlists]
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid role")
	}
	if !strings.Contains(err.Error(), "role must be") {
		t.Errorf("error should mention role, got: %v", err)
	}
}

func TestValidationSyncNoPrimary(t *testing.T) {
	t.Parallel()
	cfg := `
mode: sync
targets:
  - name: one
    url: http://localhost:80
    password: test
    role: replica
  - name: two
    url: http://localhost:81
    password: test
    role: replica
sync:
  primary: one
  resources: [adlists]
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for no primary")
	}
}

func TestValidationSyncMultiplePrimaries(t *testing.T) {
	t.Parallel()
	cfg := `
mode: sync
targets:
  - name: one
    url: http://localhost:80
    password: test
    role: primary
  - name: two
    url: http://localhost:81
    password: test
    role: primary
sync:
  primary: one
  resources: [adlists]
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for multiple primaries")
	}
}

func TestValidationSyncMissingPrimaryField(t *testing.T) {
	t.Parallel()
	cfg := `
mode: sync
targets:
  - name: one
    url: http://localhost:80
    password: test
    role: primary
  - name: two
    url: http://localhost:81
    password: test
    role: replica
sync:
  resources: [adlists]
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for missing sync.primary")
	}
	if !strings.Contains(err.Error(), "sync.primary is required") {
		t.Errorf("error should mention sync.primary, got: %v", err)
	}
}

func TestValidationSyncPrimaryPointsToReplica(t *testing.T) {
	t.Parallel()
	cfg := `
mode: sync
targets:
  - name: one
    url: http://localhost:80
    password: test
    role: primary
  - name: two
    url: http://localhost:81
    password: test
    role: replica
sync:
  primary: two
  resources: [adlists]
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error when sync.primary points to a replica")
	}
	if !strings.Contains(err.Error(), "must reference a target with role: primary") {
		t.Errorf("error should mention role: primary, got: %v", err)
	}
}

func TestValidationSyncPrimaryMismatch(t *testing.T) {
	t.Parallel()
	cfg := `
mode: sync
targets:
  - name: one
    url: http://localhost:80
    password: test
    role: primary
  - name: two
    url: http://localhost:81
    password: test
    role: replica
sync:
  primary: nonexistent
  resources: [adlists]
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for primary mismatch")
	}
	if !strings.Contains(err.Error(), "must reference a target with role: primary") {
		t.Errorf("error should mention reference, got: %v", err)
	}
}

func TestValidationSyncNoResources(t *testing.T) {
	t.Parallel()
	cfg := `
mode: sync
targets:
  - name: one
    url: http://localhost:80
    password: test
    role: primary
  - name: two
    url: http://localhost:81
    password: test
    role: replica
sync:
  primary: one
  resources: []
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for empty resources")
	}
	if !strings.Contains(err.Error(), "must list at least one resource") {
		t.Errorf("error should mention resources, got: %v", err)
	}
}

func TestValidationSyncInvalidResource(t *testing.T) {
	t.Parallel()
	cfg := `
mode: sync
targets:
  - name: one
    url: http://localhost:80
    password: test
    role: primary
  - name: two
    url: http://localhost:81
    password: test
    role: replica
sync:
  primary: one
  resources: [invalid_thing]
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid resource")
	}
	if !strings.Contains(err.Error(), "unknown resource") {
		t.Errorf("error should mention unknown resource, got: %v", err)
	}
}

func TestValidationSyncModeValid(t *testing.T) {
	t.Parallel()
	cfg := `
mode: sync
targets:
  - name: primary
    url: http://localhost:80
    password: test
    role: primary
  - name: replica
    url: http://localhost:81
    password: test
    role: replica
sync:
  primary: primary
  resources: [adlists, deny, allow]
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err != nil {
		t.Fatalf("valid sync config should not error: %v", err)
	}
}

func TestValidationEmptyGroupName(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
groups:
  - name: ""
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for empty group name")
	}
}

func TestValidationEmptyAdlistURL(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
adlists:
  - url: ""
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for empty adlist URL")
	}
}

func TestValidationEmptyDenyDomain(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
deny:
  - domain: ""
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for empty deny domain")
	}
}

func TestValidationInvalidAllowDomain(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
allow:
  - domain: "not a domain!"
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid allow domain")
	}
}

func TestValidationDuplicateAllowDomain(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
allow:
  - domain: safe.example.com
  - domain: safe.example.com
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for duplicate allow domain")
	}
	if !strings.Contains(err.Error(), "duplicate domain") {
		t.Errorf("error should mention duplicate, got: %v", err)
	}
}

func TestValidationLocalDNSInvalidIP(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
local_dns:
  - domain: nas.lan
    ip: not-an-ip
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid IP")
	}
	if !strings.Contains(err.Error(), "invalid IP") {
		t.Errorf("error should mention invalid IP, got: %v", err)
	}
}

func TestValidationLocalDNSInvalidDomain(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
local_dns:
  - domain: "not a domain!"
    ip: 192.168.1.1
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid local DNS domain")
	}
}

func TestValidationClientEmptyMatch(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
clients:
  - match: ""
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for empty client match")
	}
	if !strings.Contains(err.Error(), "match is required") {
		t.Errorf("error should mention match, got: %v", err)
	}
}

func TestValidationClientUndefinedGroup(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
clients:
  - match: 192.168.1.1
    groups: [nonexistent]
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for undefined group in client")
	}
	if !strings.Contains(err.Error(), "undefined group") {
		t.Errorf("error should mention undefined group, got: %v", err)
	}
}

func TestLoadInvalidYAML(t *testing.T) {
	t.Parallel()
	path := writeTestConfig(t, "{{{{invalid yaml")
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid YAML")
	}
}

func TestLoadMissingFile(t *testing.T) {
	t.Parallel()
	_, _, err := Load("/nonexistent/path/config.yml")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestDefaultSyncInterval(t *testing.T) {
	t.Parallel()
	cfg := `
mode: sync
targets:
  - name: primary
    url: http://localhost:80
    password: test
    role: primary
  - name: replica
    url: http://localhost:81
    password: test
    role: replica
sync:
  primary: primary
  resources: [adlists]
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if c.Sync.Interval.Duration != 5*time.Minute {
		t.Errorf("default sync interval = %v, want 5m", c.Sync.Interval.Duration)
	}
}

func TestClientWithPlainIP(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
clients:
  - match: 192.168.1.100
    groups: []
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err != nil {
		t.Fatalf("plain IP should be valid, got: %v", err)
	}
}

func TestLocalDNSPurgeDefault(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if c.Reconcile.LocalDNSPurge {
		t.Error("LocalDNSPurge should default to false")
	}
}

func TestLocalDNSPurgeExplicitTrue(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
reconcile:
  local_dns_purge: true
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !c.Reconcile.LocalDNSPurge {
		t.Error("LocalDNSPurge should be true when explicitly set")
	}
}

func TestNegativeReconcileInterval(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
reconcile:
  interval: -1m
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for negative interval")
	}
	if !strings.Contains(err.Error(), "reconcile.interval must be at least 10s") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSubMinimumReconcileInterval(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
reconcile:
  interval: 1s
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for sub-minimum interval")
	}
	if !strings.Contains(err.Error(), "reconcile.interval must be at least 10s") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSubMinimumScrapeInterval(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
metrics:
  scrape_interval: 2s
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for sub-minimum scrape interval")
	}
	if !strings.Contains(err.Error(), "scrape_interval must be at least 5s") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSubMinimumNewDomainsInterval(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
metrics:
  new_domains_interval: 10s
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for sub-minimum new_domains_interval")
	}
	if !strings.Contains(err.Error(), "new_domains_interval must be at least 1m0s") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestDefaultNewDomainsIntervalPassValidation(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("default new_domains_interval should pass: %v", err)
	}
	if c.Metrics.NewDomainsInterval.Duration != DefaultNewDomainsInterval {
		t.Errorf("default new_domains_interval = %v, want %v", c.Metrics.NewDomainsInterval.Duration, DefaultNewDomainsInterval)
	}
}

func TestNewDomainsToggleDefaultsEnabled(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("config should load: %v", err)
	}
	if !c.Metrics.Collectors.IsEnabled("new_domains") {
		t.Error("new_domains collector should default to enabled")
	}
}

func TestNewDomainsToggleCanBeDisabled(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
metrics:
  collectors:
    new_domains: false
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("config should load: %v", err)
	}
	if c.Metrics.Collectors.IsEnabled("new_domains") {
		t.Error("new_domains collector should be disabled")
	}
}

func TestValidIntervalsPass(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
reconcile:
  interval: 30s
metrics:
  scrape_interval: 10s
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err != nil {
		t.Fatalf("valid intervals should pass: %v", err)
	}
}

func TestDefaultIntervalPassValidation(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("default intervals should pass: %v", err)
	}
	if c.Reconcile.Interval.Duration != 0 {
		if c.Reconcile.Interval.Duration < MinReconcileInterval {
			t.Errorf("default reconcile interval %v below minimum", c.Reconcile.Interval.Duration)
		}
	}
	if c.Metrics.ScrapeInterval.Duration < MinScrapeInterval {
		t.Errorf("default scrape interval %v below minimum", c.Metrics.ScrapeInterval.Duration)
	}
}

func TestDenyKindDefault(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
deny:
  - domain: ads.example.com
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if c.Deny[0].Kind != "exact" {
		t.Errorf("Kind = %q, want exact", c.Deny[0].Kind)
	}
}

func TestDenyKindRegex(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
deny:
  - domain: "(^|\\.)ads\\."
    kind: regex
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err != nil {
		t.Fatalf("regex kind should be valid: %v", err)
	}
}

func TestDenyKindInvalid(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
deny:
  - domain: ads.example.com
    kind: wildcard
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid kind")
	}
	if !strings.Contains(err.Error(), "kind must be") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestDenyRegexInvalidPattern(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
deny:
  - domain: "[invalid"
    kind: regex
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid regex")
	}
	if !strings.Contains(err.Error(), "invalid regex") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestCNAMEValid(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
cname:
  - domain: app.example.com
    target: server.example.com
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if len(c.CNAME) != 1 {
		t.Fatalf("expected 1 CNAME, got %d", len(c.CNAME))
	}
	if c.CNAME[0].Domain != "app.example.com" || c.CNAME[0].Target != "server.example.com" {
		t.Errorf("unexpected CNAME: %+v", c.CNAME[0])
	}
}

func TestCNAMEEmptyDomain(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
cname:
  - domain: ""
    target: server.example.com
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for empty CNAME domain")
	}
	if !strings.Contains(err.Error(), "domain is required") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestCNAMEEmptyTarget(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
cname:
  - domain: app.example.com
    target: ""
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for empty CNAME target")
	}
	if !strings.Contains(err.Error(), "target is required") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestCNAMEPurgeDefault(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if c.Reconcile.CNAMEPurge {
		t.Error("CNAMEPurge should default to false")
	}
}

func TestLogLevelDefault(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if c.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want info", c.LogLevel)
	}
	if c.LogFormat != "text" {
		t.Errorf("LogFormat = %q, want text", c.LogFormat)
	}
}

func TestLogLevelValid(t *testing.T) {
	t.Parallel()
	for _, level := range []string{"debug", "info", "warn", "error"} {
		cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
log_level: ` + level + `
`
		path := writeTestConfig(t, cfg)
		_, _, err := Load(path)
		if err != nil {
			t.Errorf("log_level %q should be valid, got: %v", level, err)
		}
	}
}

func TestLogLevelInvalid(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
log_level: trace
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid log_level")
	}
	if !strings.Contains(err.Error(), "log_level must be") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestLogFormatInvalid(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
log_format: xml
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid log_format")
	}
	if !strings.Contains(err.Error(), "log_format must be") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestAPIConfigDefaults(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost
    password: pw
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	api := c.Targets[0].API
	if got := api.TimeoutOrDefault(); got != 30*time.Second {
		t.Errorf("TimeoutOrDefault() = %v, want 30s", got)
	}
	if got := api.MaxConcurrentOrDefault(); got != 4 {
		t.Errorf("MaxConcurrentOrDefault() = %d, want 4", got)
	}
}

func TestAPIConfigExplicit(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost
    password: pw
    api:
      timeout: 45s
      max_concurrent: 1
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	api := c.Targets[0].API
	if got := api.TimeoutOrDefault(); got != 45*time.Second {
		t.Errorf("TimeoutOrDefault() = %v, want 45s", got)
	}
	if got := api.MaxConcurrentOrDefault(); got != 1 {
		t.Errorf("MaxConcurrentOrDefault() = %d, want 1", got)
	}
}

func TestAPIConfigNegativeTimeout(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost
    password: pw
    api:
      timeout: -5s
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for negative timeout")
	}
	if !strings.Contains(err.Error(), "api.timeout") {
		t.Errorf("error should mention api.timeout, got: %v", err)
	}
}

func TestAPIConfigNegativeMaxConcurrent(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost
    password: pw
    api:
      max_concurrent: -1
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for negative max_concurrent")
	}
	if !strings.Contains(err.Error(), "api.max_concurrent") {
		t.Errorf("error should mention api.max_concurrent, got: %v", err)
	}
}

func TestSyncLocalDNSPurge(t *testing.T) {
	t.Parallel()
	base := `
mode: sync
targets:
  - name: primary
    url: http://localhost:80
    password: test
    role: primary
  - name: replica
    url: http://localhost:81
    password: test
    role: replica
sync:
  primary: primary
  resources: [local_dns]
`
	tests := []struct {
		name  string
		extra string
		want  bool
	}{
		{"default mirrors", "", true},
		{"explicit true", "  local_dns_purge: true\n", true},
		{"explicit false", "  local_dns_purge: false\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, _, err := Load(writeTestConfig(t, base+tt.extra))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.Sync.PurgeLocalDNS(); got != tt.want {
				t.Errorf("PurgeLocalDNS() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDiff(t *testing.T) {
	t.Parallel()
	old := &Config{
		Mode:    ModeSync,
		Sync:    SyncConfig{Interval: Duration{5 * time.Minute}},
		Targets: []Target{{Name: "a", Password: "x"}, {Name: "b"}},
	}
	cur := &Config{
		Mode:    ModeSync,
		Sync:    SyncConfig{Interval: Duration{time.Minute}},
		Targets: []Target{{Name: "a", Password: "y"}, {Name: "c"}},
	}
	d := Diff(old, cur)

	if strings.Join(d.Changed, ",") != "targets,sync" {
		t.Errorf("changed = %v, want [targets sync]", d.Changed)
	}
	if strings.Join(d.Added, ",") != "c" || strings.Join(d.Removed, ",") != "b" {
		t.Errorf("added=%v removed=%v", d.Added, d.Removed)
	}
}

func TestTargetLogValueOmitsPassword(t *testing.T) {
	t.Parallel()
	tg := Target{Name: "pi", URL: "http://10.0.0.2:8080", Password: "s3cret", Role: "replica"}
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("x", "target", tg)
	out := buf.String()
	if strings.Contains(out, "s3cret") {
		t.Errorf("password leaked: %s", out)
	}
	if !strings.Contains(out, "target.name=pi") || !strings.Contains(out, "target.host=10.0.0.2:8080") {
		t.Errorf("unexpected output: %s", out)
	}
}

func TestExcludeWarningsCollected(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: pi
    url: http://localhost:80
    password: test
    file: pi.yml
`
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "pi.yml"), []byte("exclude:\n  deny:\n    - domain: missing.example\n"), 0o644)
	path := filepath.Join(dir, "forseti.yml")
	_ = os.WriteFile(path, []byte(cfg), 0o644)

	_, resolved, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(resolved[0].Warnings) != 1 || !strings.Contains(resolved[0].Warnings[0], "missing.example") {
		t.Errorf("warnings = %v", resolved[0].Warnings)
	}
}

func TestValidationDuplicateAllowlistURL(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
allowlists:
  - url: https://example.com/allow.txt
  - url: https://example.com/allow.txt
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for duplicate allowlist URL")
	}
	if !strings.Contains(err.Error(), "duplicate allowlist URL") {
		t.Errorf("error should mention duplicate allowlist URL, got: %v", err)
	}
}

func TestValidationAllowlistUndefinedGroup(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
allowlists:
  - url: https://example.com/allow.txt
    groups: [nonexistent]
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for undefined group in allowlist")
	}
	if !strings.Contains(err.Error(), "references undefined group") {
		t.Errorf("error should mention undefined group, got: %v", err)
	}
}

func TestValidationGroupNameCRLF(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
groups:
  - name: "bad\ngroup"
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for group name with LF")
	}
	if !strings.Contains(err.Error(), "invalid characters") {
		t.Errorf("error should mention invalid characters, got: %v", err)
	}
}

func TestValidationGroupNameNull(t *testing.T) {
	t.Parallel()
	cfg := "targets:\n  - name: test\n    url: http://localhost:80\n    password: test\ngroups:\n  - name: \"bad\\x00group\"\n"
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for group name with null byte")
	}
	if !strings.Contains(err.Error(), "invalid characters") {
		t.Errorf("error should mention invalid characters, got: %v", err)
	}
}

func TestValidationTopStatsCountTooHigh(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
metrics:
  top_stats_count: 200
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for top_stats_count > 100")
	}
	if !strings.Contains(err.Error(), "top_stats_count") {
		t.Errorf("error should mention top_stats_count, got: %v", err)
	}
}

func TestValidationHistoryIntervalTooShort(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
metrics:
  history_interval: 30s
`
	path := writeTestConfig(t, cfg)
	_, _, err := Load(path)
	if err == nil {
		t.Fatal("expected error for history_interval < 1m")
	}
	if !strings.Contains(err.Error(), "history_interval") {
		t.Errorf("error should mention history_interval, got: %v", err)
	}
}

func TestNewTogglesDefaultDisabled(t *testing.T) {
	t.Parallel()
	var ct CollectorToggles
	for _, name := range []string{"top_domains", "top_clients", "history", "system"} {
		if ct.IsEnabled(name) {
			t.Errorf("toggle %q should default to disabled", name)
		}
	}
}

func TestNewTogglesExplicitlyEnabled(t *testing.T) {
	t.Parallel()
	tr := true
	ct := CollectorToggles{
		TopDomains: &tr,
		TopClients: &tr,
		History:    &tr,
		System:     &tr,
	}
	for _, name := range []string{"top_domains", "top_clients", "history", "system"} {
		if !ct.IsEnabled(name) {
			t.Errorf("toggle %q should be enabled when set to true", name)
		}
	}
}

func TestDefaultTopStatsCount(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if c.Metrics.TopStatsCount != DefaultTopStatsCount {
		t.Errorf("TopStatsCount = %d, want %d", c.Metrics.TopStatsCount, DefaultTopStatsCount)
	}
}

func TestDefaultHistoryInterval(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
`
	path := writeTestConfig(t, cfg)
	c, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if c.Metrics.HistoryInterval.Duration != DefaultHistoryInterval {
		t.Errorf("HistoryInterval = %v, want %v", c.Metrics.HistoryInterval.Duration, DefaultHistoryInterval)
	}
}

func TestAllowlistsInResolvedTarget(t *testing.T) {
	t.Parallel()
	cfg := `
targets:
  - name: test
    url: http://localhost:80
    password: test
groups:
  - name: default
allowlists:
  - url: https://example.com/allow.txt
    groups: [default]
`
	path := writeTestConfig(t, cfg)
	_, resolved, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if len(resolved) != 1 {
		t.Fatalf("expected 1 resolved target, got %d", len(resolved))
	}
	if len(resolved[0].Allowlists) != 1 {
		t.Errorf("expected 1 allowlist, got %d", len(resolved[0].Allowlists))
	}
	if resolved[0].Allowlists[0].URL != "https://example.com/allow.txt" {
		t.Errorf("allowlist URL = %q, want https://example.com/allow.txt", resolved[0].Allowlists[0].URL)
	}
}
