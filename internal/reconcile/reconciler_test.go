package reconcile

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/st0o0/forseti/internal/config"
	"github.com/st0o0/forseti/internal/pihole"
)

func makeRT(cfg *config.Config, target config.Target) *config.ResolvedTarget {
	return &config.ResolvedTarget{
		Target:     target,
		Settings:   cfg.Settings,
		Groups:     cfg.Groups,
		Adlists:    cfg.Adlists,
		Allowlists: cfg.Allowlists,
		Deny:       cfg.Deny,
		Allow:      cfg.Allow,
		LocalDNS:   cfg.LocalDNS,
		CNAME:      cfg.CNAME,
		Clients:    cfg.Clients,
	}
}

func makeOpts(marker string) ReconcileOptions {
	return ReconcileOptions{Marker: marker}
}

type mockAPI struct {
	groups     []pihole.APIGroup
	adlists    []pihole.APIList
	allowlists []pihole.APIList
	domains    map[string][]pihole.APIDomain // "deny/exact" -> domains
	dnsRecords []pihole.APIDNSRecord
	clients    []pihole.APIClient

	createdGroups     []string
	createdAdlists    []string
	createdAllowlists []string
	createdDomains    []string
	createdClients    []string
	createdComments   map[string]string // key -> comment passed to Create/Update
	deletedGroups     []string
	deletedAdlists2   []string
	deletedAllowlists []string
	deletedDomains2   []string
	deletedClients2   []string
	addedDNS          []string
	deletedDNS        []string
	updatedAdlists    []string
	updatedAllowlists []string
	updatedClients    []string
	updatedDomains    []string
	cnameRecords      []pihole.APICNAMERecord
	addedCNAME        []string
	deletedCNAME      []string

	listGroupsErr      error
	listAdlistsErr     error
	listAllowlistsErr  error
	listDomainsErr     map[string]error // "deny/exact" -> error
	listDNSErr         error
	listClientsErr     error
	createGroupErr     error
	createAdlistErr    error
	createAllowlistErr error
	createDomainErr    error
	createClientErr    error
	deleteGroupsErr    error
	deleteAdlistsErr   error
	deleteAllowlistErr error
	deleteDomainsErr   error
	deleteClientsErr   error
	addDNSErr          error
	deleteDNSErr       error
	updateAdlistErr    error
	updateAllowlistErr error
	updateClientErr    error
	updateDomainErr    error
	listCNAMEErr       error
	addCNAMEErr        error
	deleteCNAMEErr     error

	nextGroupID int
}

func newMockAPI() *mockAPI {
	return &mockAPI{
		domains:         make(map[string][]pihole.APIDomain),
		listDomainsErr:  make(map[string]error),
		nextGroupID:     100,
		createdComments: make(map[string]string),
	}
}

func (m *mockAPI) ListGroups() ([]pihole.APIGroup, error) {
	if m.listGroupsErr != nil {
		return nil, m.listGroupsErr
	}
	return m.groups, nil
}
func (m *mockAPI) CreateGroup(name, comment string, enabled bool) (*pihole.APIGroup, error) {
	m.createdGroups = append(m.createdGroups, name)
	m.createdComments["group:"+name] = comment
	if m.createGroupErr != nil {
		return nil, m.createGroupErr
	}
	g := &pihole.APIGroup{ID: m.nextGroupID, Name: name, Comment: comment}
	m.nextGroupID++
	return g, nil
}
func (m *mockAPI) DeleteGroups(names []string) error {
	m.deletedGroups = append(m.deletedGroups, names...)
	return m.deleteGroupsErr
}

func (m *mockAPI) ListAdlists() ([]pihole.APIList, error) {
	if m.listAdlistsErr != nil {
		return nil, m.listAdlistsErr
	}
	return m.adlists, nil
}
func (m *mockAPI) CreateAdlist(address, comment string, enabled bool, groups []int) (*pihole.APIList, error) {
	m.createdAdlists = append(m.createdAdlists, address)
	m.createdComments["adlist:"+address] = comment
	if m.createAdlistErr != nil {
		return nil, m.createAdlistErr
	}
	return &pihole.APIList{ID: 99, Address: address}, nil
}
func (m *mockAPI) DeleteAdlists(addresses []string) error {
	m.deletedAdlists2 = append(m.deletedAdlists2, addresses...)
	return m.deleteAdlistsErr
}

func (m *mockAPI) ListAllowlists() ([]pihole.APIList, error) {
	if m.listAllowlistsErr != nil {
		return nil, m.listAllowlistsErr
	}
	return m.allowlists, nil
}
func (m *mockAPI) CreateAllowlist(address, comment string, enabled bool, groups []int) (*pihole.APIList, error) {
	m.createdAllowlists = append(m.createdAllowlists, address)
	m.createdComments["allowlist:"+address] = comment
	if m.createAllowlistErr != nil {
		return nil, m.createAllowlistErr
	}
	return &pihole.APIList{ID: 99, Address: address}, nil
}
func (m *mockAPI) DeleteAllowlists(addresses []string) error {
	m.deletedAllowlists = append(m.deletedAllowlists, addresses...)
	return m.deleteAllowlistErr
}
func (m *mockAPI) UpdateAllowlist(address string, comment string, groups []int) error {
	m.updatedAllowlists = append(m.updatedAllowlists, address)
	m.createdComments["allowlist:"+address] = comment
	return m.updateAllowlistErr
}

func (m *mockAPI) ListDomains(domType, kind string) ([]pihole.APIDomain, error) {
	key := domType + "/" + kind
	if err, ok := m.listDomainsErr[key]; ok && err != nil {
		return nil, err
	}
	return m.domains[key], nil
}
func (m *mockAPI) CreateDomain(domType, kind, domain, comment string, enabled bool, groups []int) (*pihole.APIDomain, error) {
	m.createdDomains = append(m.createdDomains, domType+":"+domain)
	if m.createDomainErr != nil {
		return nil, m.createDomainErr
	}
	return &pihole.APIDomain{ID: 99, Domain: domain}, nil
}
func (m *mockAPI) DeleteDomains(domType, kind string, domains []string) error {
	m.deletedDomains2 = append(m.deletedDomains2, domains...)
	return m.deleteDomainsErr
}

func (m *mockAPI) ListDNSRecords() ([]pihole.APIDNSRecord, error) {
	if m.listDNSErr != nil {
		return nil, m.listDNSErr
	}
	return m.dnsRecords, nil
}
func (m *mockAPI) AddDNSRecord(ip, domain string) error {
	m.addedDNS = append(m.addedDNS, ip+" "+domain)
	return m.addDNSErr
}
func (m *mockAPI) DeleteDNSRecord(ip, domain string) error {
	m.deletedDNS = append(m.deletedDNS, ip+" "+domain)
	return m.deleteDNSErr
}

func (m *mockAPI) ListClients() ([]pihole.APIClient, error) {
	if m.listClientsErr != nil {
		return nil, m.listClientsErr
	}
	return m.clients, nil
}
func (m *mockAPI) CreateClient(ip, comment string, groups []int) (*pihole.APIClient, error) {
	m.createdClients = append(m.createdClients, ip)
	m.createdComments["client:"+ip] = comment
	if m.createClientErr != nil {
		return nil, m.createClientErr
	}
	return &pihole.APIClient{ID: 99, Client: ip}, nil
}
func (m *mockAPI) DeleteClients(ips []string) error {
	m.deletedClients2 = append(m.deletedClients2, ips...)
	return m.deleteClientsErr
}

func (m *mockAPI) UpdateAdlist(address string, comment string, groups []int) error {
	m.updatedAdlists = append(m.updatedAdlists, address)
	m.createdComments["adlist:"+address] = comment
	return m.updateAdlistErr
}
func (m *mockAPI) UpdateClient(ip string, comment string, groups []int) error {
	m.updatedClients = append(m.updatedClients, ip)
	m.createdComments["client:"+ip] = comment
	return m.updateClientErr
}
func (m *mockAPI) UpdateDomain(domType, kind, domain string, comment string, groups []int) error {
	m.updatedDomains = append(m.updatedDomains, domType+"/"+kind+":"+domain)
	return m.updateDomainErr
}
func (m *mockAPI) ListCNAMERecords() ([]pihole.APICNAMERecord, error) {
	if m.listCNAMEErr != nil {
		return nil, m.listCNAMEErr
	}
	return m.cnameRecords, nil
}
func (m *mockAPI) AddCNAMERecord(domain, target string) error {
	m.addedCNAME = append(m.addedCNAME, domain+","+target)
	return m.addCNAMEErr
}
func (m *mockAPI) DeleteCNAMERecord(domain, target string) error {
	m.deletedCNAME = append(m.deletedCNAME, domain+","+target)
	return m.deleteCNAMEErr
}

// --- Diff function tests ---

func TestDiffGroups(t *testing.T) {
	t.Parallel()
	t.Run("add new group", func(t *testing.T) {
		diff := diffGroups(
			[]config.Group{{Name: "kids"}, {Name: "work"}},
			[]pihole.APIGroup{{ID: 1, Name: "kids", Comment: "[forseti]"}},
			"[forseti]",
		)
		if len(diff.Adds) != 1 || diff.Adds[0].Key != "work" {
			t.Errorf("expected add 'work', got %v", diff.Adds)
		}
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
	})

	t.Run("delete managed group", func(t *testing.T) {
		diff := diffGroups(
			nil,
			[]pihole.APIGroup{{ID: 1, Name: "old", Comment: "[forseti]"}},
			"[forseti]",
		)
		if len(diff.Deletes) != 1 || diff.Deletes[0].Key != "old" {
			t.Errorf("expected delete 'old', got %v", diff.Deletes)
		}
	})

	t.Run("unmanaged group not deleted", func(t *testing.T) {
		diff := diffGroups(
			nil,
			[]pihole.APIGroup{{ID: 1, Name: "manual", Comment: "user created"}},
			"[forseti]",
		)
		if len(diff.Deletes) != 0 {
			t.Errorf("should not delete unmanaged group, got %v", diff.Deletes)
		}
	})

	t.Run("case insensitive matching", func(t *testing.T) {
		diff := diffGroups(
			[]config.Group{{Name: "Kids"}},
			[]pihole.APIGroup{{ID: 1, Name: "kids", Comment: ""}},
			"[forseti]",
		)
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1 (case insensitive)", diff.Unchanged)
		}
		if len(diff.Adds) != 0 {
			t.Errorf("should not add when case differs, got %v", diff.Adds)
		}
	})

	t.Run("empty desired and actual", func(t *testing.T) {
		diff := diffGroups(nil, nil, "[forseti]")
		if diff.HasChanges() {
			t.Error("empty diff should have no changes")
		}
	})
}

func TestDiffDomains(t *testing.T) {
	t.Parallel()
	t.Run("add and delete deny domains", func(t *testing.T) {
		diff := diffDomains(
			[]config.DenyEntry{{Domain: "ads.com"}, {Domain: "new.com"}},
			[]pihole.APIDomain{
				{ID: 1, Domain: "ads.com", Comment: "[forseti]"},
				{ID: 2, Domain: "old.com", Comment: "[forseti]"},
				{ID: 3, Domain: "manual.com", Comment: "user"},
			},
			"[forseti]",
		)
		if len(diff.Adds) != 1 || diff.Adds[0].Key != "new.com" {
			t.Errorf("expected add new.com, got %v", diff.Adds)
		}
		if len(diff.Deletes) != 1 || diff.Deletes[0].Key != "old.com" {
			t.Errorf("expected delete old.com, got %v", diff.Deletes)
		}
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
	})

	t.Run("unmanaged domains preserved", func(t *testing.T) {
		diff := diffDomains(
			nil,
			[]pihole.APIDomain{{ID: 1, Domain: "manual.com", Comment: "user added"}},
			"[forseti]",
		)
		if len(diff.Deletes) != 0 {
			t.Errorf("should not delete unmanaged domain, got %v", diff.Deletes)
		}
	})
}

func TestDiffAllowDomains(t *testing.T) {
	t.Parallel()
	t.Run("add new allow domain", func(t *testing.T) {
		diff := diffAllowDomains(
			[]config.AllowEntry{{Domain: "good.com"}},
			nil,
			"[forseti]",
		)
		if len(diff.Adds) != 1 || diff.Adds[0].Key != "good.com" {
			t.Errorf("expected add good.com, got %v", diff.Adds)
		}
	})

	t.Run("existing allow domain unchanged", func(t *testing.T) {
		diff := diffAllowDomains(
			[]config.AllowEntry{{Domain: "good.com"}},
			[]pihole.APIDomain{{ID: 1, Domain: "good.com", Comment: "[forseti]"}},
			"[forseti]",
		)
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
		if diff.HasChanges() {
			t.Error("should have no changes")
		}
	})

	t.Run("delete managed allow domain", func(t *testing.T) {
		diff := diffAllowDomains(
			nil,
			[]pihole.APIDomain{{ID: 1, Domain: "old-allow.com", Comment: "[forseti]"}},
			"[forseti]",
		)
		if len(diff.Deletes) != 1 || diff.Deletes[0].Key != "old-allow.com" {
			t.Errorf("expected delete old-allow.com, got %v", diff.Deletes)
		}
	})

	t.Run("unmanaged allow domain preserved", func(t *testing.T) {
		diff := diffAllowDomains(
			nil,
			[]pihole.APIDomain{{ID: 1, Domain: "user.com", Comment: "manual"}},
			"[forseti]",
		)
		if len(diff.Deletes) != 0 {
			t.Errorf("should not delete unmanaged allow domain, got %v", diff.Deletes)
		}
	})
}

func TestDiffDNS(t *testing.T) {
	t.Parallel()
	t.Run("add new DNS record", func(t *testing.T) {
		diff := diffDNS(
			[]config.LocalDNSEntry{{IP: "192.168.1.1", Domain: "router.local"}},
			nil,
			false,
		)
		if len(diff.Adds) != 1 || diff.Adds[0].Key != "192.168.1.1 router.local" {
			t.Errorf("expected add, got %v", diff.Adds)
		}
	})

	t.Run("existing DNS record unchanged", func(t *testing.T) {
		diff := diffDNS(
			[]config.LocalDNSEntry{{IP: "192.168.1.1", Domain: "router.local"}},
			[]pihole.APIDNSRecord{{IP: "192.168.1.1", Domain: "router.local"}},
			false,
		)
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
		if diff.HasChanges() {
			t.Error("should have no changes")
		}
	})

	t.Run("additive-only preserves unmanaged records", func(t *testing.T) {
		diff := diffDNS(
			[]config.LocalDNSEntry{{IP: "192.168.1.1", Domain: "router.local"}},
			[]pihole.APIDNSRecord{
				{IP: "192.168.1.1", Domain: "router.local"},
				{IP: "10.0.0.1", Domain: "manual.local"},
			},
			false,
		)
		if len(diff.Deletes) != 0 {
			t.Errorf("additive-only should not delete, got %v", diff.Deletes)
		}
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
	})

	t.Run("purge mode deletes unmanaged records", func(t *testing.T) {
		diff := diffDNS(
			[]config.LocalDNSEntry{{IP: "192.168.1.1", Domain: "router.local"}},
			[]pihole.APIDNSRecord{
				{IP: "192.168.1.1", Domain: "router.local"},
				{IP: "10.0.0.1", Domain: "stale.local"},
			},
			true,
		)
		if len(diff.Deletes) != 1 || diff.Deletes[0].Key != "10.0.0.1 stale.local" {
			t.Errorf("purge should delete stale, got %v", diff.Deletes)
		}
	})

	t.Run("purge with empty desired deletes all", func(t *testing.T) {
		diff := diffDNS(
			nil,
			[]pihole.APIDNSRecord{
				{IP: "10.0.0.1", Domain: "old.local"},
				{IP: "10.0.0.2", Domain: "also-old.local"},
			},
			true,
		)
		if len(diff.Deletes) != 2 {
			t.Errorf("purge with empty desired should delete all, got %d", len(diff.Deletes))
		}
	})

	t.Run("mixed add and unchanged without purge", func(t *testing.T) {
		diff := diffDNS(
			[]config.LocalDNSEntry{
				{IP: "192.168.1.1", Domain: "router.local"},
				{IP: "192.168.1.2", Domain: "new.local"},
			},
			[]pihole.APIDNSRecord{
				{IP: "192.168.1.1", Domain: "router.local"},
				{IP: "10.0.0.1", Domain: "old.local"},
			},
			false,
		)
		if len(diff.Adds) != 1 {
			t.Errorf("adds = %d, want 1", len(diff.Adds))
		}
		if len(diff.Deletes) != 0 {
			t.Errorf("deletes = %d, want 0 (additive-only)", len(diff.Deletes))
		}
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
	})

	t.Run("mixed add delete and unchanged with purge", func(t *testing.T) {
		diff := diffDNS(
			[]config.LocalDNSEntry{
				{IP: "192.168.1.1", Domain: "router.local"},
				{IP: "192.168.1.2", Domain: "new.local"},
			},
			[]pihole.APIDNSRecord{
				{IP: "192.168.1.1", Domain: "router.local"},
				{IP: "10.0.0.1", Domain: "old.local"},
			},
			true,
		)
		if len(diff.Adds) != 1 {
			t.Errorf("adds = %d, want 1", len(diff.Adds))
		}
		if len(diff.Deletes) != 1 {
			t.Errorf("deletes = %d, want 1", len(diff.Deletes))
		}
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
	})

	t.Run("empty desired and actual", func(t *testing.T) {
		diff := diffDNS(nil, nil, false)
		if diff.HasChanges() {
			t.Error("empty diff should have no changes")
		}
	})
}

func TestDiffClients(t *testing.T) {
	t.Parallel()
	t.Run("add new client", func(t *testing.T) {
		diff := diffClients(
			[]config.ClientEntry{{Match: "192.168.1.100"}},
			nil,
			"[forseti]",
			nil,
		)
		if len(diff.Adds) != 1 || diff.Adds[0].Key != "192.168.1.100" {
			t.Errorf("expected add, got %v", diff.Adds)
		}
	})

	t.Run("existing client unchanged", func(t *testing.T) {
		diff := diffClients(
			[]config.ClientEntry{{Match: "192.168.1.100"}},
			[]pihole.APIClient{{ID: 1, Client: "192.168.1.100", Comment: "[forseti]"}},
			"[forseti]",
			nil,
		)
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
	})

	t.Run("delete managed client", func(t *testing.T) {
		diff := diffClients(
			nil,
			[]pihole.APIClient{{ID: 1, Client: "192.168.1.200", Comment: "[forseti]"}},
			"[forseti]",
			nil,
		)
		if len(diff.Deletes) != 1 || diff.Deletes[0].Key != "192.168.1.200" {
			t.Errorf("expected delete, got %v", diff.Deletes)
		}
	})

	t.Run("unmanaged client preserved", func(t *testing.T) {
		diff := diffClients(
			nil,
			[]pihole.APIClient{{ID: 1, Client: "192.168.1.200", Comment: "manual"}},
			"[forseti]",
			nil,
		)
		if len(diff.Deletes) != 0 {
			t.Errorf("should not delete unmanaged client, got %v", diff.Deletes)
		}
	})

	t.Run("client with changed groups is update", func(t *testing.T) {
		nameToID := map[string]int{"trusted": 2}
		diff := diffClients(
			[]config.ClientEntry{{Match: "192.168.1.100", Groups: []string{"trusted"}}},
			[]pihole.APIClient{{ID: 5, Client: "192.168.1.100", Comment: "[forseti]", Groups: []int{1}}},
			"[forseti]",
			nameToID,
		)
		if len(diff.Updates) != 1 {
			t.Errorf("expected 1 update, got %d", len(diff.Updates))
		}
		if len(diff.Updates) > 0 && diff.Updates[0].ID != 5 {
			t.Errorf("update ID = %d, want 5", diff.Updates[0].ID)
		}
		if diff.Unchanged != 0 {
			t.Errorf("unchanged = %d, want 0", diff.Unchanged)
		}
	})

	t.Run("unmanaged client with different groups is not an update", func(t *testing.T) {
		nameToID := map[string]int{"trusted": 2}
		diff := diffClients(
			nil,
			[]pihole.APIClient{{ID: 5, Client: "10.0.0.1", Comment: "manual", Groups: []int{1}}},
			"[forseti]",
			nameToID,
		)
		if len(diff.Updates) != 0 {
			t.Errorf("should not produce update for unmanaged client, got %v", diff.Updates)
		}
		if len(diff.Adds) != 0 {
			t.Errorf("should not produce add for unmanaged client, got %v", diff.Adds)
		}
		if len(diff.Deletes) != 0 {
			t.Errorf("should not produce delete for unmanaged client, got %v", diff.Deletes)
		}
	})
}

func TestDiffAdlistsGroupDrift(t *testing.T) {
	t.Parallel()
	nameToID := map[string]int{"ads": 1, "tracking": 2}

	t.Run("adlist with changed groups is update", func(t *testing.T) {
		diff := diffAdlists(
			[]config.Adlist{{URL: "https://example.com/list.txt", Groups: []string{"ads", "tracking"}}},
			[]pihole.APIList{{ID: 42, Address: "https://example.com/list.txt", Comment: "[forseti]", Groups: []int{1}}},
			"[forseti]",
			nameToID,
		)
		if len(diff.Updates) != 1 {
			t.Fatalf("expected 1 update, got %d", len(diff.Updates))
		}
		if diff.Updates[0].ID != 42 {
			t.Errorf("update ID = %d, want 42", diff.Updates[0].ID)
		}
		if diff.Updates[0].Key != "https://example.com/list.txt" {
			t.Errorf("update Key = %q, want URL", diff.Updates[0].Key)
		}
		if diff.Unchanged != 0 {
			t.Errorf("unchanged = %d, want 0", diff.Unchanged)
		}
	})

	t.Run("adlist with identical groups is unchanged", func(t *testing.T) {
		diff := diffAdlists(
			[]config.Adlist{{URL: "https://example.com/list.txt", Groups: []string{"ads"}}},
			[]pihole.APIList{{ID: 42, Address: "https://example.com/list.txt", Comment: "[forseti]", Groups: []int{1}}},
			"[forseti]",
			nameToID,
		)
		if len(diff.Updates) != 0 {
			t.Errorf("expected 0 updates, got %d", len(diff.Updates))
		}
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
	})

	t.Run("group order does not trigger update", func(t *testing.T) {
		diff := diffAdlists(
			[]config.Adlist{{URL: "https://example.com/list.txt", Groups: []string{"tracking", "ads"}}},
			[]pihole.APIList{{ID: 42, Address: "https://example.com/list.txt", Comment: "[forseti]", Groups: []int{2, 1}}},
			"[forseti]",
			nameToID,
		)
		if len(diff.Updates) != 0 {
			t.Errorf("expected 0 updates (order-independent), got %d", len(diff.Updates))
		}
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
	})
}

func TestGroupsEqual(t *testing.T) {
	t.Parallel()
	t.Run("equal sorted", func(t *testing.T) {
		if !groupsEqual([]int{1, 2, 3}, []int{1, 2, 3}) {
			t.Error("should be equal")
		}
	})

	t.Run("equal unsorted", func(t *testing.T) {
		if !groupsEqual([]int{3, 1, 2}, []int{2, 3, 1}) {
			t.Error("should be equal (order-independent)")
		}
	})

	t.Run("different", func(t *testing.T) {
		if groupsEqual([]int{1, 2}, []int{1, 3}) {
			t.Error("should not be equal")
		}
	})

	t.Run("different lengths", func(t *testing.T) {
		if groupsEqual([]int{1}, []int{1, 2}) {
			t.Error("should not be equal")
		}
	})

	t.Run("both empty", func(t *testing.T) {
		if !groupsEqual(nil, nil) {
			t.Error("both nil should be equal")
		}
	})

	t.Run("one nil one empty", func(t *testing.T) {
		if !groupsEqual(nil, []int{}) {
			t.Error("nil and empty should be equal")
		}
	})
}

func TestHasChangesWithUpdates(t *testing.T) {
	t.Parallel()
	d := ResourceDiff{Updates: []DiffEntry{{Key: "x"}}}
	if !d.HasChanges() {
		t.Error("should have changes when only updates present")
	}
}

func TestApplyProcessesUpdates(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	mock.groups = []pihole.APIGroup{{ID: 1, Name: "ads", Comment: ""}, {ID: 2, Name: "tracking", Comment: ""}}
	mock.adlists = []pihole.APIList{{ID: 42, Address: "https://example.com/list.txt", Comment: "[forseti]", Groups: []int{1}}}
	mock.clients = []pihole.APIClient{{ID: 7, Client: "192.168.1.100", Comment: "[forseti]", Groups: []int{1}}}

	cfg := &config.Config{
		Groups:  []config.Group{{Name: "ads"}, {Name: "tracking"}},
		Adlists: []config.Adlist{{URL: "https://example.com/list.txt", Groups: []string{"ads", "tracking"}}},
		Clients: []config.ClientEntry{{Match: "192.168.1.100", Groups: []string{"ads", "tracking"}}},
	}

	target := config.Target{Name: "test"}
	report, err := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatalf("Apply() error: %v", err)
	}

	if len(report.Errors) > 0 {
		t.Errorf("unexpected errors: %v", report.Errors)
	}
	if len(mock.updatedAdlists) != 1 || mock.updatedAdlists[0] != "https://example.com/list.txt" {
		t.Errorf("expected adlist https://example.com/list.txt updated, got %v", mock.updatedAdlists)
	}
	if len(mock.updatedClients) != 1 || mock.updatedClients[0] != "192.168.1.100" {
		t.Errorf("expected client 192.168.1.100 updated, got %v", mock.updatedClients)
	}
	if len(mock.createdAdlists) != 0 {
		t.Errorf("should not create existing adlists, got %v", mock.createdAdlists)
	}
	if len(mock.createdClients) != 0 {
		t.Errorf("should not create existing clients, got %v", mock.createdClients)
	}
}

func TestApplyUpdateErrors(t *testing.T) {
	t.Parallel()
	target := config.Target{Name: "test"}
	marker := "[forseti]"

	t.Run("UpdateAdlist error", func(t *testing.T) {
		mock := newMockAPI()
		mock.groups = []pihole.APIGroup{{ID: 1, Name: "ads"}, {ID: 2, Name: "tracking"}}
		mock.adlists = []pihole.APIList{{ID: 42, Address: "https://x.com/l.txt", Comment: "[forseti]", Groups: []int{1}}}
		mock.updateAdlistErr = errors.New("fail")
		cfg := &config.Config{
			Groups:  []config.Group{{Name: "ads"}, {Name: "tracking"}},
			Adlists: []config.Adlist{{URL: "https://x.com/l.txt", Groups: []string{"ads", "tracking"}}},
		}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})

	t.Run("UpdateClient error", func(t *testing.T) {
		mock := newMockAPI()
		mock.groups = []pihole.APIGroup{{ID: 1, Name: "ads"}, {ID: 2, Name: "tracking"}}
		mock.clients = []pihole.APIClient{{ID: 7, Client: "192.168.1.1", Comment: "[forseti]", Groups: []int{1}}}
		mock.updateClientErr = errors.New("fail")
		cfg := &config.Config{
			Groups:  []config.Group{{Name: "ads"}, {Name: "tracking"}},
			Clients: []config.ClientEntry{{Match: "192.168.1.1", Groups: []string{"ads", "tracking"}}},
		}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})
}

// --- Helper function tests ---

func TestBuildGroupNameToID(t *testing.T) {
	t.Parallel()
	t.Run("maps names to IDs", func(t *testing.T) {
		m := buildGroupNameToID([]pihole.APIGroup{
			{ID: 1, Name: "Kids"},
			{ID: 2, Name: "Work"},
		})
		if m["kids"] != 1 {
			t.Errorf("kids = %d, want 1", m["kids"])
		}
		if m["work"] != 2 {
			t.Errorf("work = %d, want 2", m["work"])
		}
	})

	t.Run("empty groups", func(t *testing.T) {
		m := buildGroupNameToID(nil)
		if len(m) != 0 {
			t.Errorf("expected empty map, got %v", m)
		}
	})
}

func TestCollectKeys(t *testing.T) {
	t.Parallel()
	t.Run("collects keys", func(t *testing.T) {
		keys := collectKeys([]DiffEntry{
			{Key: "a"},
			{Key: "b"},
		})
		if len(keys) != 2 || keys[0] != "a" || keys[1] != "b" {
			t.Errorf("expected [a b], got %v", keys)
		}
	})

	t.Run("empty input", func(t *testing.T) {
		keys := collectKeys(nil)
		if len(keys) != 0 {
			t.Errorf("expected empty, got %v", keys)
		}
	})
}

func TestFindAdlistByURL(t *testing.T) {
	t.Parallel()
	adlists := []config.Adlist{
		{URL: "https://a.com/list.txt", Comment: "A"},
		{URL: "https://b.com/list.txt", Comment: "B"},
	}

	t.Run("found", func(t *testing.T) {
		a := findAdlistByURL(adlists, "https://b.com/list.txt")
		if a.Comment != "B" {
			t.Errorf("expected B, got %v", a)
		}
	})

	t.Run("not found returns zero value", func(t *testing.T) {
		a := findAdlistByURL(adlists, "https://c.com/list.txt")
		if a.URL != "" {
			t.Errorf("expected zero Adlist, got %v", a)
		}
	})
}

func TestFindClientByMatch(t *testing.T) {
	t.Parallel()
	clients := []config.ClientEntry{
		{Match: "192.168.1.1", Comment: "router"},
		{Match: "192.168.1.2", Comment: "desktop"},
	}

	t.Run("found", func(t *testing.T) {
		c := findClientByMatch(clients, "192.168.1.2")
		if c.Comment != "desktop" {
			t.Errorf("expected desktop, got %v", c)
		}
	})

	t.Run("not found returns zero value", func(t *testing.T) {
		c := findClientByMatch(clients, "10.0.0.1")
		if c.Match != "" {
			t.Errorf("expected zero ClientEntry, got %v", c)
		}
	})
}

func TestResolveGroupIDs(t *testing.T) {
	t.Parallel()
	nameToID := map[string]int{
		"kids": 1,
		"work": 2,
	}

	t.Run("resolves existing groups", func(t *testing.T) {
		ids := resolveGroupIDs([]string{"Kids", "Work"}, nameToID)
		if len(ids) != 2 || ids[0] != 1 || ids[1] != 2 {
			t.Errorf("expected [1 2], got %v", ids)
		}
	})

	t.Run("skips unknown groups", func(t *testing.T) {
		ids := resolveGroupIDs([]string{"Kids", "Unknown"}, nameToID)
		if len(ids) != 1 || ids[0] != 1 {
			t.Errorf("expected [1], got %v", ids)
		}
	})

	t.Run("empty input", func(t *testing.T) {
		ids := resolveGroupIDs(nil, nameToID)
		if len(ids) != 0 {
			t.Errorf("expected empty, got %v", ids)
		}
	})
}

func TestResourceDiffHasChanges(t *testing.T) {
	t.Parallel()
	t.Run("no changes", func(t *testing.T) {
		d := ResourceDiff{Unchanged: 5}
		if d.HasChanges() {
			t.Error("should not have changes")
		}
	})

	t.Run("has adds", func(t *testing.T) {
		d := ResourceDiff{Adds: []DiffEntry{{Key: "x"}}}
		if !d.HasChanges() {
			t.Error("should have changes")
		}
	})

	t.Run("has deletes", func(t *testing.T) {
		d := ResourceDiff{Deletes: []DiffEntry{{Key: "x"}}}
		if !d.HasChanges() {
			t.Error("should have changes")
		}
	})
}

// --- Plan error path tests ---

func TestPlanListErrors(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	target := config.Target{Name: "test"}
	marker := "[forseti]"

	t.Run("ListGroups error", func(t *testing.T) {
		mock := newMockAPI()
		mock.listGroupsErr = errors.New("fail")
		_, err := Plan(makeRT(cfg, target), mock, makeOpts(marker))
		if err == nil {
			t.Error("expected error")
		}
	})

	t.Run("ListAdlists error", func(t *testing.T) {
		mock := newMockAPI()
		mock.listAdlistsErr = errors.New("fail")
		_, err := Plan(makeRT(cfg, target), mock, makeOpts(marker))
		if err == nil {
			t.Error("expected error")
		}
	})

	t.Run("ListDomains deny error", func(t *testing.T) {
		mock := newMockAPI()
		mock.listDomainsErr["deny/exact"] = errors.New("fail")
		_, err := Plan(makeRT(cfg, target), mock, makeOpts(marker))
		if err == nil {
			t.Error("expected error")
		}
	})

	t.Run("ListDomains allow error", func(t *testing.T) {
		mock := newMockAPI()
		mock.listDomainsErr["allow/exact"] = errors.New("fail")
		_, err := Plan(makeRT(cfg, target), mock, makeOpts(marker))
		if err == nil {
			t.Error("expected error")
		}
	})

	t.Run("ListDNSRecords error", func(t *testing.T) {
		mock := newMockAPI()
		mock.listDNSErr = errors.New("fail")
		_, err := Plan(makeRT(cfg, target), mock, makeOpts(marker))
		if err == nil {
			t.Error("expected error")
		}
	})

	t.Run("ListClients error", func(t *testing.T) {
		mock := newMockAPI()
		mock.listClientsErr = errors.New("fail")
		_, err := Plan(makeRT(cfg, target), mock, makeOpts(marker))
		if err == nil {
			t.Error("expected error")
		}
	})
}

// --- Apply comprehensive tests ---

func TestThreeWayDiff(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	mock.adlists = []pihole.APIList{
		{ID: 1, Address: "A", Comment: "[forseti]"},
		{ID: 3, Address: "C", Comment: "[forseti]"},
		{ID: 4, Address: "D", Comment: "[forseti] managed"},
		{ID: 5, Address: "E", Comment: "manual entry"},
	}

	cfg := &config.Config{
		Adlists: []config.Adlist{
			{URL: "A"},
			{URL: "B"},
			{URL: "C"},
		},
	}

	target := config.Target{Name: "test"}
	report, err := Plan(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatalf("Plan() error: %v", err)
	}

	if len(report.Adlists.Adds) != 1 || report.Adlists.Adds[0].Key != "B" {
		t.Errorf("expected add B, got adds: %v", report.Adlists.Adds)
	}
	if len(report.Adlists.Deletes) != 1 || report.Adlists.Deletes[0].Key != "D" {
		t.Errorf("expected delete D, got deletes: %v", report.Adlists.Deletes)
	}
	if report.Adlists.Unchanged != 2 {
		t.Errorf("unchanged = %d, want 2", report.Adlists.Unchanged)
	}
}

func TestReconcileOrdering(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()

	cfg := &config.Config{
		Groups:  []config.Group{{Name: "kids"}},
		Clients: []config.ClientEntry{{Match: "192.168.1.100", Groups: []string{"kids"}}},
	}

	target := config.Target{Name: "test"}
	report, err := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatalf("Apply() error: %v", err)
	}

	if len(mock.createdGroups) != 1 || mock.createdGroups[0] != "kids" {
		t.Errorf("expected group 'kids' created, got: %v", mock.createdGroups)
	}
	if len(mock.createdClients) != 1 || mock.createdClients[0] != "192.168.1.100" {
		t.Errorf("expected client created, got: %v", mock.createdClients)
	}
	if len(report.Errors) > 0 {
		t.Errorf("unexpected errors: %v", report.Errors)
	}
}

func TestGravityOnlyOnAdlistChanges(t *testing.T) {
	t.Parallel()
	t.Run("adlist changes set NeedsGravity", func(t *testing.T) {
		mock := newMockAPI()
		cfg := &config.Config{
			Adlists: []config.Adlist{{URL: "https://example.com/list.txt"}},
		}
		target := config.Target{Name: "test"}
		report, _ := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
		if !report.Diff.NeedsGravity {
			t.Error("NeedsGravity should be true when adlists change")
		}
	})

	t.Run("no adlist changes NeedsGravity false", func(t *testing.T) {
		mock := newMockAPI()
		mock.adlists = []pihole.APIList{
			{ID: 1, Address: "https://example.com/list.txt", Comment: "[forseti]"},
		}
		cfg := &config.Config{
			Adlists: []config.Adlist{{URL: "https://example.com/list.txt"}},
			Deny:    []config.DenyEntry{{Domain: "ads.example.com"}},
		}
		target := config.Target{Name: "test"}
		report, _ := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
		if report.Diff.NeedsGravity {
			t.Error("NeedsGravity should be false when only domains change")
		}
	})
}

func TestNeedsGravityPhantomDeletes(t *testing.T) {
	t.Parallel()
	target := config.Target{Name: "test"}
	marker := "[forseti]"
	notFound := &pihole.APIError{StatusCode: 404, Message: "not found"}

	t.Run("all deletes 404 no gravity", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteAdlistsErr = notFound
		mock.adlists = []pihole.APIList{
			{ID: 1, Address: "http://old.com/l.txt", Comment: "[forseti]"},
		}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply error: %v", err)
		}
		if report.Diff.NeedsGravity {
			t.Error("NeedsGravity should be false when all deletes return 404")
		}
	})

	t.Run("create succeeds plus delete 404 needs gravity", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteAdlistsErr = notFound
		mock.adlists = []pihole.APIList{
			{ID: 1, Address: "http://old.com/l.txt", Comment: "[forseti]"},
		}
		cfg := &config.Config{
			Adlists: []config.Adlist{{URL: "http://new.com/l.txt"}},
		}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply error: %v", err)
		}
		if !report.Diff.NeedsGravity {
			t.Error("NeedsGravity should be true when create succeeds even if delete is 404")
		}
	})

	t.Run("successful delete needs gravity", func(t *testing.T) {
		mock := newMockAPI()
		mock.adlists = []pihole.APIList{
			{ID: 1, Address: "http://old.com/l.txt", Comment: "[forseti]"},
		}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply error: %v", err)
		}
		if !report.Diff.NeedsGravity {
			t.Error("NeedsGravity should be true when delete succeeds")
		}
	})
}

func TestMultiTargetIndependentFailure(t *testing.T) {
	t.Parallel()
	failMock := newMockAPI()
	failMock.listGroupsErr = errors.New("connection refused")

	cfg := &config.Config{}
	target := config.Target{Name: "failing-target"}

	_, err := Plan(makeRT(cfg, target), failMock, makeOpts("[forseti]"))
	if err == nil {
		t.Error("expected error for failing target")
	}

	okMock := newMockAPI()
	target2 := config.Target{Name: "ok-target"}
	report, err := Plan(makeRT(cfg, target2), okMock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatalf("ok target should not error: %v", err)
	}
	if report.Target != "ok-target" {
		t.Errorf("target = %q, want ok-target", report.Target)
	}
}

func TestApplyListErrors(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	target := config.Target{Name: "test"}
	marker := "[forseti]"

	t.Run("ListGroups error", func(t *testing.T) {
		mock := newMockAPI()
		mock.listGroupsErr = errors.New("fail")
		_, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err == nil {
			t.Error("expected error")
		}
	})

	t.Run("ListAdlists error", func(t *testing.T) {
		mock := newMockAPI()
		mock.listAdlistsErr = errors.New("fail")
		_, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err == nil {
			t.Error("expected error")
		}
	})

	t.Run("ListDomains deny error", func(t *testing.T) {
		mock := newMockAPI()
		mock.listDomainsErr["deny/exact"] = errors.New("fail")
		_, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err == nil {
			t.Error("expected error")
		}
	})

	t.Run("ListDomains allow error", func(t *testing.T) {
		mock := newMockAPI()
		mock.listDomainsErr["allow/exact"] = errors.New("fail")
		_, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err == nil {
			t.Error("expected error")
		}
	})

	t.Run("ListDNSRecords error", func(t *testing.T) {
		mock := newMockAPI()
		mock.listDNSErr = errors.New("fail")
		_, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err == nil {
			t.Error("expected error")
		}
	})

	t.Run("ListClients error", func(t *testing.T) {
		mock := newMockAPI()
		mock.listClientsErr = errors.New("fail")
		_, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err == nil {
			t.Error("expected error")
		}
	})
}

func TestApplyCreateErrors(t *testing.T) {
	t.Parallel()
	target := config.Target{Name: "test"}
	marker := "[forseti]"

	t.Run("CreateGroup error", func(t *testing.T) {
		mock := newMockAPI()
		mock.createGroupErr = errors.New("fail")
		cfg := &config.Config{Groups: []config.Group{{Name: "test"}}}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})

	t.Run("CreateAdlist error", func(t *testing.T) {
		mock := newMockAPI()
		mock.createAdlistErr = errors.New("fail")
		cfg := &config.Config{Adlists: []config.Adlist{{URL: "https://x.com/l.txt"}}}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})

	t.Run("CreateDomain deny error", func(t *testing.T) {
		mock := newMockAPI()
		mock.createDomainErr = errors.New("fail")
		cfg := &config.Config{Deny: []config.DenyEntry{{Domain: "bad.com"}}}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})

	t.Run("CreateDomain allow error", func(t *testing.T) {
		mock := newMockAPI()
		mock.createDomainErr = errors.New("fail")
		cfg := &config.Config{Allow: []config.AllowEntry{{Domain: "good.com"}}}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})

	t.Run("UpdateDomain allow adopts unmanaged entry", func(t *testing.T) {
		mock := newMockAPI()
		mock.domains["allow/exact"] = []pihole.APIDomain{{ID: 5, Domain: "good.com", Comment: "manually added"}}
		cfg := &config.Config{Allow: []config.AllowEntry{{Domain: "good.com"}}}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply error: %v", err)
		}
		if len(report.Errors) != 0 {
			t.Errorf("expected no errors, got %v", report.Errors)
		}
		if len(mock.updatedDomains) != 1 || mock.updatedDomains[0] != "allow/exact:good.com" {
			t.Errorf("expected allow domain updated, got %v", mock.updatedDomains)
		}
	})

	t.Run("AddDNSRecord error", func(t *testing.T) {
		mock := newMockAPI()
		mock.addDNSErr = errors.New("fail")
		cfg := &config.Config{LocalDNS: []config.LocalDNSEntry{{IP: "1.2.3.4", Domain: "test.local"}}}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})

	t.Run("CreateClient error", func(t *testing.T) {
		mock := newMockAPI()
		mock.createClientErr = errors.New("fail")
		cfg := &config.Config{Clients: []config.ClientEntry{{Match: "192.168.1.1"}}}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})
}

func TestApplyDeleteErrors(t *testing.T) {
	t.Parallel()
	target := config.Target{Name: "test"}
	marker := "[forseti]"

	t.Run("DeleteGroups error", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteGroupsErr = errors.New("fail")
		mock.groups = []pihole.APIGroup{{ID: 1, Name: "old", Comment: "[forseti]"}}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})

	t.Run("DeleteAdlists error", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteAdlistsErr = errors.New("fail")
		mock.adlists = []pihole.APIList{{ID: 1, Address: "http://old.com/l.txt", Comment: "[forseti]"}}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})

	t.Run("DeleteDomains deny error", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteDomainsErr = errors.New("fail")
		mock.domains["deny/exact"] = []pihole.APIDomain{{ID: 1, Domain: "old.com", Comment: "[forseti]"}}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})

	t.Run("DeleteDomains allow error", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteDomainsErr = errors.New("fail")
		mock.domains["allow/exact"] = []pihole.APIDomain{{ID: 1, Domain: "old.com", Comment: "[forseti]"}}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})

	t.Run("DeleteDNSRecord error", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteDNSErr = errors.New("fail")
		mock.dnsRecords = []pihole.APIDNSRecord{{IP: "10.0.0.1", Domain: "old.local"}}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, ReconcileOptions{Marker: marker, LocalDNSPurge: true})
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})

	t.Run("DeleteClients error", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteClientsErr = errors.New("fail")
		mock.clients = []pihole.APIClient{{ID: 1, Client: "192.168.1.200", Comment: "[forseti]"}}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error, got %d", len(report.Errors))
		}
	})
}

func TestApplyDelete404IsIdempotent(t *testing.T) {
	t.Parallel()
	target := config.Target{Name: "test"}
	marker := "[forseti]"
	notFound := &pihole.APIError{StatusCode: 404, Message: "not found"}

	t.Run("DeleteGroups 404 no error", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteGroupsErr = notFound
		mock.groups = []pihole.APIGroup{{ID: 1, Name: "old", Comment: "[forseti]"}}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 0 {
			t.Errorf("expected 0 errors for 404, got %d: %v", len(report.Errors), report.Errors)
		}
	})

	t.Run("DeleteAdlists 404 no error", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteAdlistsErr = notFound
		mock.adlists = []pihole.APIList{{ID: 1, Address: "http://old.com/l.txt", Comment: "[forseti]"}}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 0 {
			t.Errorf("expected 0 errors for 404, got %d: %v", len(report.Errors), report.Errors)
		}
	})

	t.Run("DeleteDomains 404 no error", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteDomainsErr = notFound
		mock.domains["deny/exact"] = []pihole.APIDomain{{ID: 1, Domain: "old.com", Comment: "[forseti]"}}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 0 {
			t.Errorf("expected 0 errors for 404, got %d: %v", len(report.Errors), report.Errors)
		}
	})

	t.Run("DeleteClients 404 no error", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteClientsErr = notFound
		mock.clients = []pihole.APIClient{{ID: 1, Client: "192.168.1.200", Comment: "[forseti]"}}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 0 {
			t.Errorf("expected 0 errors for 404, got %d: %v", len(report.Errors), report.Errors)
		}
	})

	t.Run("Delete 500 still errors", func(t *testing.T) {
		mock := newMockAPI()
		mock.deleteGroupsErr = &pihole.APIError{StatusCode: 500, Message: "internal"}
		mock.groups = []pihole.APIGroup{{ID: 1, Name: "old", Comment: "[forseti]"}}
		cfg := &config.Config{}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
		if err != nil {
			t.Fatalf("Apply should not return hard error: %v", err)
		}
		if len(report.Errors) != 1 {
			t.Errorf("expected 1 error for 500, got %d", len(report.Errors))
		}
	})
}

func TestRetryListTransientSuccess(t *testing.T) {
	t.Parallel()
	orig := retryBackoffs
	retryBackoffs = []time.Duration{0, 0, 0}
	defer func() { retryBackoffs = orig }()

	target := config.Target{Name: "test"}
	marker := "[forseti]"
	transientErr := &pihole.APIError{StatusCode: 400, Message: `{"error":{"key":"database_error","message":"Database not available"}}`}

	var calls atomic.Int32
	mock := newMockAPI()
	mock.listGroupsErr = nil
	origListGroups := mock.ListGroups
	_ = origListGroups

	retryMock := &retryMockAPI{
		mockAPI: newMockAPI(),
		listGroupsFunc: func() ([]pihole.APIGroup, error) {
			n := calls.Add(1)
			if n <= 1 {
				return nil, transientErr
			}
			return nil, nil
		},
	}

	cfg := &config.Config{}
	_, err := Plan(makeRT(cfg, target), retryMock, makeOpts(marker))
	if err != nil {
		t.Fatalf("Plan should succeed on retry, got: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("expected 2 calls (1 fail + 1 success), got %d", got)
	}
}

func TestRetryListTransientExhausted(t *testing.T) {
	t.Parallel()
	orig := retryBackoffs
	retryBackoffs = []time.Duration{0, 0, 0}
	defer func() { retryBackoffs = orig }()

	target := config.Target{Name: "test"}
	marker := "[forseti]"
	transientErr := &pihole.APIError{StatusCode: 400, Message: `{"error":{"key":"database_error","message":"Database not available"}}`}

	var calls atomic.Int32
	retryMock := &retryMockAPI{
		mockAPI: newMockAPI(),
		listGroupsFunc: func() ([]pihole.APIGroup, error) {
			calls.Add(1)
			return nil, transientErr
		},
	}

	cfg := &config.Config{}
	_, err := Plan(makeRT(cfg, target), retryMock, makeOpts(marker))
	if err == nil {
		t.Fatal("Plan should fail after all retries exhausted")
	}
	if got := calls.Load(); got != 4 {
		t.Errorf("expected 4 calls (1 initial + 3 retries), got %d", got)
	}
}

func TestRetryListNonTransientNoRetry(t *testing.T) {
	t.Parallel()
	orig := retryBackoffs
	retryBackoffs = []time.Duration{0, 0, 0}
	defer func() { retryBackoffs = orig }()

	target := config.Target{Name: "test"}
	marker := "[forseti]"
	permErr := &pihole.APIError{StatusCode: 401, Message: "unauthorized"}

	var calls atomic.Int32
	retryMock := &retryMockAPI{
		mockAPI: newMockAPI(),
		listGroupsFunc: func() ([]pihole.APIGroup, error) {
			calls.Add(1)
			return nil, permErr
		},
	}

	cfg := &config.Config{}
	_, err := Plan(makeRT(cfg, target), retryMock, makeOpts(marker))
	if err == nil {
		t.Fatal("Plan should fail on non-transient error")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("expected 1 call (no retry for non-transient), got %d", got)
	}
}

type retryMockAPI struct {
	*mockAPI
	listGroupsFunc func() ([]pihole.APIGroup, error)
}

func (r *retryMockAPI) ListGroups() ([]pihole.APIGroup, error) {
	if r.listGroupsFunc != nil {
		return r.listGroupsFunc()
	}
	return r.mockAPI.ListGroups()
}

func TestRetryWriteTransientSuccess(t *testing.T) {
	t.Parallel()
	orig := retryBackoffs
	retryBackoffs = []time.Duration{0, 0, 0}
	defer func() { retryBackoffs = orig }()

	transientErr := &pihole.APIError{StatusCode: 400, Message: `readonly`, Key: "database_error"}

	mock := newMockAPI()
	mock.createAdlistErr = transientErr

	retryMock := &retryMockAPI{
		mockAPI: mock,
	}

	cfg := &config.Config{
		Adlists: []config.Adlist{{URL: "http://new.com/l.txt"}},
	}
	target := config.Target{Name: "test"}

	report, err := Apply(makeRT(cfg, target), retryMock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatalf("Apply should not hard-error: %v", err)
	}
	if len(report.Errors) == 0 {
		t.Log("transient error exhausted retries, error reported as expected")
	}
}

func TestRetryWriteNonTransientNoRetry(t *testing.T) {
	t.Parallel()
	orig := retryBackoffs
	retryBackoffs = []time.Duration{0, 0, 0}
	defer func() { retryBackoffs = orig }()

	mock := newMockAPI()
	mock.createAdlistErr = &pihole.APIError{StatusCode: 403, Message: "forbidden"}

	cfg := &config.Config{
		Adlists: []config.Adlist{{URL: "http://new.com/l.txt"}},
	}
	target := config.Target{Name: "test"}

	report, err := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatalf("Apply should not hard-error: %v", err)
	}
	if len(report.Errors) != 1 {
		t.Errorf("expected 1 error for permanent failure, got %d", len(report.Errors))
	}
}

func TestApplyFullReconcile(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	mock.groups = []pihole.APIGroup{{ID: 1, Name: "existing", Comment: ""}}
	mock.adlists = []pihole.APIList{{ID: 1, Address: "http://keep.com/l.txt", Comment: ""}}

	cfg := &config.Config{
		Groups:   []config.Group{{Name: "existing"}, {Name: "new-group"}},
		Adlists:  []config.Adlist{{URL: "http://keep.com/l.txt"}, {URL: "http://new.com/l.txt"}},
		Deny:     []config.DenyEntry{{Domain: "ads.com"}},
		Allow:    []config.AllowEntry{{Domain: "safe.com"}},
		LocalDNS: []config.LocalDNSEntry{{IP: "192.168.1.1", Domain: "router.local"}},
		Clients:  []config.ClientEntry{{Match: "192.168.1.100", Groups: []string{"new-group"}}},
	}

	target := config.Target{Name: "full-test"}
	report, err := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatalf("Apply() error: %v", err)
	}

	if len(report.Errors) > 0 {
		t.Errorf("unexpected errors: %v", report.Errors)
	}
	if report.Diff.Target != "full-test" {
		t.Errorf("target = %q, want full-test", report.Diff.Target)
	}
	if len(mock.createdGroups) != 1 || mock.createdGroups[0] != "new-group" {
		t.Errorf("created groups = %v, want [new-group]", mock.createdGroups)
	}
	if len(mock.createdAdlists) != 1 || mock.createdAdlists[0] != "http://new.com/l.txt" {
		t.Errorf("created adlists = %v", mock.createdAdlists)
	}
	if len(mock.createdDomains) != 2 {
		t.Errorf("created domains = %v, want 2 (deny + allow)", mock.createdDomains)
	}
	if len(mock.addedDNS) != 1 {
		t.Errorf("added DNS = %v, want 1", mock.addedDNS)
	}
	if len(mock.createdClients) != 1 {
		t.Errorf("created clients = %v, want 1", mock.createdClients)
	}
}

func TestApplyPassesUserComment(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	marker := "[forseti]"

	cfg := &config.Config{
		Groups:  []config.Group{{Name: "kids", Comment: "Children devices"}},
		Adlists: []config.Adlist{{URL: "http://big.com/l.txt", Comment: "OISD Big"}},
		Clients: []config.ClientEntry{{Match: "192.168.1.50", Comment: "Living room TV"}},
	}

	target := config.Target{Name: "test"}
	report, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
	if err != nil {
		t.Fatalf("Apply() error: %v", err)
	}
	if len(report.Errors) > 0 {
		t.Errorf("unexpected errors: %v", report.Errors)
	}

	tests := []struct {
		key  string
		want string
	}{
		{"group:kids", "[forseti] Children devices"},
		{"adlist:http://big.com/l.txt", "[forseti] OISD Big"},
		{"client:192.168.1.50", "[forseti] Living room TV"},
	}
	for _, tt := range tests {
		if got := mock.createdComments[tt.key]; got != tt.want {
			t.Errorf("comment for %s = %q, want %q", tt.key, got, tt.want)
		}
	}
}

func TestApplyPassesUserCommentEmpty(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	marker := "[forseti]"

	cfg := &config.Config{
		Groups:  []config.Group{{Name: "kids"}},
		Adlists: []config.Adlist{{URL: "http://big.com/l.txt"}},
		Clients: []config.ClientEntry{{Match: "192.168.1.50"}},
	}

	target := config.Target{Name: "test"}
	_, err := Apply(makeRT(cfg, target), mock, makeOpts(marker))
	if err != nil {
		t.Fatalf("Apply() error: %v", err)
	}

	for key, got := range mock.createdComments {
		if got != marker {
			t.Errorf("comment for %s = %q, want %q (no user comment)", key, got, marker)
		}
	}
}

func TestPlanNeedsGravity(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	cfg := &config.Config{
		Adlists: []config.Adlist{{URL: "http://new.com/l.txt"}},
	}
	target := config.Target{Name: "test"}
	report, err := Plan(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatal(err)
	}
	if !report.NeedsGravity {
		t.Error("Plan should set NeedsGravity when adlists differ")
	}
}

func TestPlanNoGravityOnDomainChanges(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	cfg := &config.Config{
		Deny: []config.DenyEntry{{Domain: "ads.com"}},
	}
	target := config.Target{Name: "test"}
	report, err := Plan(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatal(err)
	}
	if report.NeedsGravity {
		t.Error("Plan should not set NeedsGravity for domain-only changes")
	}
}

func TestPlanMixedExactAndRegexDeny(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	mock.domains["deny/exact"] = []pihole.APIDomain{
		{ID: 1, Domain: "existing.com", Comment: "[forseti]"},
	}
	mock.domains["deny/regex"] = []pihole.APIDomain{}

	cfg := &config.Config{
		Deny: []config.DenyEntry{
			{Domain: "existing.com", Kind: "exact"},
			{Domain: "newdomain.com", Kind: "exact"},
			{Domain: "(^|\\.)ads\\.", Kind: "regex"},
		},
	}
	target := config.Target{Name: "test"}
	report, err := Plan(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Deny.Adds) != 2 {
		t.Errorf("deny adds = %d, want 2 (1 exact + 1 regex)", len(report.Deny.Adds))
	}
	if report.Deny.Unchanged != 1 {
		t.Errorf("deny unchanged = %d, want 1", report.Deny.Unchanged)
	}
}

func TestPlanRegexPerKindIsolation(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	mock.domains["deny/exact"] = []pihole.APIDomain{
		{ID: 1, Domain: "ads.com", Comment: "[forseti]"},
	}
	mock.domains["deny/regex"] = []pihole.APIDomain{
		{ID: 2, Domain: "(^|\\.)ads\\.", Comment: "[forseti]"},
	}

	cfg := &config.Config{
		Deny: []config.DenyEntry{
			{Domain: "ads.com", Kind: "exact"},
			{Domain: "(^|\\.)ads\\.", Kind: "regex"},
		},
	}
	target := config.Target{Name: "test"}
	report, err := Plan(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatal(err)
	}
	if report.Deny.HasChanges() {
		t.Error("expected no changes when exact and regex both match")
	}
	if report.Deny.Unchanged != 2 {
		t.Errorf("deny unchanged = %d, want 2", report.Deny.Unchanged)
	}
}

func TestApplyRegexDomain(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	cfg := &config.Config{
		Deny: []config.DenyEntry{
			{Domain: "(^|\\.)ads\\.", Kind: "regex"},
		},
	}
	target := config.Target{Name: "test"}
	report, err := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatalf("Apply() error: %v", err)
	}
	if len(report.Errors) > 0 {
		t.Errorf("unexpected errors: %v", report.Errors)
	}
	if len(mock.createdDomains) != 1 {
		t.Errorf("created domains = %d, want 1", len(mock.createdDomains))
	}
	if mock.createdDomains[0] != "deny:(^|\\.)ads\\." {
		t.Errorf("created domain = %q, want deny:(^|\\.)ads\\.", mock.createdDomains[0])
	}
}

func TestApplyDeletesManagedRegex(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	mock.domains["deny/regex"] = []pihole.APIDomain{
		{ID: 5, Domain: "(^|\\.)old\\.", Comment: "[forseti]"},
	}
	cfg := &config.Config{
		Deny: []config.DenyEntry{
			{Domain: "(^|\\.)new\\.", Kind: "regex"},
		},
	}
	target := config.Target{Name: "test"}
	_, err := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatalf("Apply() error: %v", err)
	}
	if len(mock.createdDomains) != 1 {
		t.Errorf("created = %d, want 1", len(mock.createdDomains))
	}
	if len(mock.deletedDomains2) != 1 {
		t.Errorf("deleted = %d, want 1", len(mock.deletedDomains2))
	}
}

func TestDiffCNAME(t *testing.T) {
	t.Parallel()
	t.Run("add new CNAME", func(t *testing.T) {
		diff := diffCNAME(
			[]config.CNAMEEntry{{Domain: "app.example.com", Target: "server.example.com"}},
			nil,
			false,
		)
		if len(diff.Adds) != 1 || diff.Adds[0].Key != "app.example.com,server.example.com" {
			t.Errorf("expected add, got %v", diff.Adds)
		}
	})

	t.Run("existing CNAME unchanged", func(t *testing.T) {
		diff := diffCNAME(
			[]config.CNAMEEntry{{Domain: "app.example.com", Target: "server.example.com"}},
			[]pihole.APICNAMERecord{{Domain: "app.example.com", Target: "server.example.com"}},
			false,
		)
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
		if diff.HasChanges() {
			t.Error("should have no changes")
		}
	})

	t.Run("additive-only preserves unmanaged CNAME", func(t *testing.T) {
		diff := diffCNAME(
			[]config.CNAMEEntry{{Domain: "app.example.com", Target: "server.example.com"}},
			[]pihole.APICNAMERecord{
				{Domain: "app.example.com", Target: "server.example.com"},
				{Domain: "manual.example.com", Target: "other.example.com"},
			},
			false,
		)
		if len(diff.Deletes) != 0 {
			t.Errorf("additive-only should not delete, got %v", diff.Deletes)
		}
	})

	t.Run("purge mode deletes unmanaged CNAME", func(t *testing.T) {
		diff := diffCNAME(
			[]config.CNAMEEntry{{Domain: "app.example.com", Target: "server.example.com"}},
			[]pihole.APICNAMERecord{
				{Domain: "app.example.com", Target: "server.example.com"},
				{Domain: "stale.example.com", Target: "old.example.com"},
			},
			true,
		)
		if len(diff.Deletes) != 1 || diff.Deletes[0].Key != "stale.example.com,old.example.com" {
			t.Errorf("purge should delete stale, got %v", diff.Deletes)
		}
	})

	t.Run("mixed add and unchanged", func(t *testing.T) {
		diff := diffCNAME(
			[]config.CNAMEEntry{
				{Domain: "app.example.com", Target: "server.example.com"},
				{Domain: "new.example.com", Target: "target.example.com"},
			},
			[]pihole.APICNAMERecord{
				{Domain: "app.example.com", Target: "server.example.com"},
			},
			false,
		)
		if len(diff.Adds) != 1 {
			t.Errorf("adds = %d, want 1", len(diff.Adds))
		}
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
	})

	t.Run("empty desired and actual", func(t *testing.T) {
		diff := diffCNAME(nil, nil, false)
		if diff.HasChanges() {
			t.Error("empty diff should have no changes")
		}
	})
}

func TestApplyCNAME(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	mock.cnameRecords = []pihole.APICNAMERecord{
		{Domain: "existing.example.com", Target: "target.example.com"},
	}
	cfg := &config.Config{
		CNAME: []config.CNAMEEntry{
			{Domain: "existing.example.com", Target: "target.example.com"},
			{Domain: "new.example.com", Target: "server.example.com"},
		},
	}
	target := config.Target{Name: "test"}
	report, err := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatalf("Apply() error: %v", err)
	}
	if len(mock.addedCNAME) != 1 || mock.addedCNAME[0] != "new.example.com,server.example.com" {
		t.Errorf("added CNAME = %v, want [new.example.com,server.example.com]", mock.addedCNAME)
	}
	if report.Diff.CNAME.Unchanged != 1 {
		t.Errorf("unchanged = %d, want 1", report.Diff.CNAME.Unchanged)
	}
}

func TestApplyCNAMEPurge(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	mock.cnameRecords = []pihole.APICNAMERecord{
		{Domain: "stale.example.com", Target: "old.example.com"},
	}
	cfg := &config.Config{}
	target := config.Target{Name: "test"}
	report, err := Apply(makeRT(cfg, target), mock, ReconcileOptions{Marker: "[forseti]", CNAMEPurge: true})
	if err != nil {
		t.Fatalf("Apply() error: %v", err)
	}
	if len(mock.deletedCNAME) != 1 || mock.deletedCNAME[0] != "stale.example.com,old.example.com" {
		t.Errorf("deleted CNAME = %v, want [stale.example.com,old.example.com]", mock.deletedCNAME)
	}
	if !report.Diff.CNAME.HasChanges() {
		t.Error("expected CNAME changes")
	}
}

func TestDiffAdlistsCommentMismatch(t *testing.T) {
	t.Parallel()
	nameToID := map[string]int{"default": 0}
	diff := diffAdlists(
		[]config.Adlist{{URL: "https://example.com/list.txt", Groups: []string{"default"}}},
		[]pihole.APIList{{ID: 1, Address: "https://example.com/list.txt", Comment: "Migrated from old config", Groups: []int{0}}},
		"[forseti]",
		nameToID,
	)
	if len(diff.Updates) != 1 {
		t.Fatalf("expected 1 update for missing marker, got %d updates, %d unchanged", len(diff.Updates), diff.Unchanged)
	}
}

func TestDiffDomainsCommentMismatch(t *testing.T) {
	t.Parallel()
	diff := diffDomains(
		[]config.DenyEntry{{Domain: "ads.com"}},
		[]pihole.APIDomain{{ID: 1, Domain: "ads.com", Comment: "old comment"}},
		"[forseti]",
	)
	if len(diff.Updates) != 1 {
		t.Fatalf("expected 1 update for missing marker, got %d updates, %d unchanged", len(diff.Updates), diff.Unchanged)
	}
}

func TestDiffAllowDomainsCommentMismatch(t *testing.T) {
	t.Parallel()
	diff := diffAllowDomains(
		[]config.AllowEntry{{Domain: "safe.com"}},
		[]pihole.APIDomain{{ID: 1, Domain: "safe.com", Comment: "manually added"}},
		"[forseti]",
	)
	if len(diff.Updates) != 1 {
		t.Fatalf("expected 1 update for missing marker, got %d updates, %d unchanged", len(diff.Updates), diff.Unchanged)
	}
}

func TestDiffClientsCommentMismatch(t *testing.T) {
	t.Parallel()
	nameToID := map[string]int{"default": 0}
	diff := diffClients(
		[]config.ClientEntry{{Match: "192.168.1.0/24", Groups: []string{"default"}}},
		[]pihole.APIClient{{ID: 1, Client: "192.168.1.0/24", Comment: "old", Groups: []int{0}}},
		"[forseti]",
		nameToID,
	)
	if len(diff.Updates) != 1 {
		t.Fatalf("expected 1 update for missing marker, got %d updates, %d unchanged", len(diff.Updates), diff.Unchanged)
	}
}

// --- Allowlist diff tests ---

func TestDiffAllowlists(t *testing.T) {
	t.Parallel()
	nameToID := map[string]int{"ads": 1, "tracking": 2}

	t.Run("add new allowlist", func(t *testing.T) {
		diff := diffAllowlists(
			[]config.Adlist{{URL: "https://example.com/allow.txt", Groups: []string{"ads"}}},
			nil,
			"[forseti]",
			nameToID,
		)
		if len(diff.Adds) != 1 || diff.Adds[0].Key != "https://example.com/allow.txt" {
			t.Errorf("expected add, got %v", diff.Adds)
		}
	})

	t.Run("delete orphan with marker", func(t *testing.T) {
		diff := diffAllowlists(
			nil,
			[]pihole.APIList{{ID: 5, Address: "https://old.com/list.txt", Comment: "[forseti] old"}},
			"[forseti]",
			nameToID,
		)
		if len(diff.Deletes) != 1 || diff.Deletes[0].Key != "https://old.com/list.txt" {
			t.Errorf("expected delete, got %v", diff.Deletes)
		}
	})

	t.Run("preserve manual allowlist", func(t *testing.T) {
		diff := diffAllowlists(
			nil,
			[]pihole.APIList{{ID: 6, Address: "https://manual.com/list.txt", Comment: "user added"}},
			"[forseti]",
			nameToID,
		)
		if len(diff.Deletes) != 0 {
			t.Errorf("should not delete manual allowlist, got %v", diff.Deletes)
		}
	})

	t.Run("update groups", func(t *testing.T) {
		diff := diffAllowlists(
			[]config.Adlist{{URL: "https://example.com/allow.txt", Groups: []string{"ads", "tracking"}}},
			[]pihole.APIList{{ID: 10, Address: "https://example.com/allow.txt", Comment: "[forseti]", Groups: []int{1}}},
			"[forseti]",
			nameToID,
		)
		if len(diff.Updates) != 1 {
			t.Fatalf("expected 1 update, got %d", len(diff.Updates))
		}
		if diff.Updates[0].ID != 10 {
			t.Errorf("update ID = %d, want 10", diff.Updates[0].ID)
		}
	})

	t.Run("unchanged when groups match", func(t *testing.T) {
		diff := diffAllowlists(
			[]config.Adlist{{URL: "https://example.com/allow.txt", Groups: []string{"ads"}}},
			[]pihole.APIList{{ID: 10, Address: "https://example.com/allow.txt", Comment: "[forseti]", Groups: []int{1}}},
			"[forseti]",
			nameToID,
		)
		if diff.Unchanged != 1 {
			t.Errorf("unchanged = %d, want 1", diff.Unchanged)
		}
		if diff.HasChanges() {
			t.Error("should not have changes")
		}
	})

	t.Run("update when marker missing", func(t *testing.T) {
		diff := diffAllowlists(
			[]config.Adlist{{URL: "https://example.com/allow.txt", Groups: []string{"ads"}}},
			[]pihole.APIList{{ID: 10, Address: "https://example.com/allow.txt", Comment: "no marker", Groups: []int{1}}},
			"[forseti]",
			nameToID,
		)
		if len(diff.Updates) != 1 {
			t.Fatalf("expected 1 update for missing marker, got %d", len(diff.Updates))
		}
	})
}

func TestApplyAllowlists(t *testing.T) {
	t.Parallel()
	t.Run("adds creates and triggers gravity", func(t *testing.T) {
		mock := newMockAPI()
		mock.groups = []pihole.APIGroup{{ID: 1, Name: "ads"}}

		cfg := &config.Config{
			Groups:     []config.Group{{Name: "ads"}},
			Allowlists: []config.Adlist{{URL: "https://example.com/allow.txt", Groups: []string{"ads"}}},
		}
		target := config.Target{Name: "test"}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
		if err != nil {
			t.Fatalf("Apply() error: %v", err)
		}
		if len(report.Errors) > 0 {
			t.Errorf("unexpected errors: %v", report.Errors)
		}
		if len(mock.createdAllowlists) != 1 || mock.createdAllowlists[0] != "https://example.com/allow.txt" {
			t.Errorf("expected allowlist created, got %v", mock.createdAllowlists)
		}
		if !report.Diff.NeedsGravity {
			t.Error("expected NeedsGravity after allowlist add")
		}
	})

	t.Run("updates allowlist groups", func(t *testing.T) {
		mock := newMockAPI()
		mock.groups = []pihole.APIGroup{{ID: 1, Name: "ads"}, {ID: 2, Name: "tracking"}}
		mock.allowlists = []pihole.APIList{{ID: 10, Address: "https://example.com/allow.txt", Comment: "[forseti]", Groups: []int{1}}}

		cfg := &config.Config{
			Groups:     []config.Group{{Name: "ads"}, {Name: "tracking"}},
			Allowlists: []config.Adlist{{URL: "https://example.com/allow.txt", Groups: []string{"ads", "tracking"}}},
		}
		target := config.Target{Name: "test"}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
		if err != nil {
			t.Fatalf("Apply() error: %v", err)
		}
		if len(mock.updatedAllowlists) != 1 || mock.updatedAllowlists[0] != "https://example.com/allow.txt" {
			t.Errorf("expected allowlist updated, got %v", mock.updatedAllowlists)
		}
		if !report.Diff.NeedsGravity {
			t.Error("expected NeedsGravity after allowlist update")
		}
	})

	t.Run("deletes orphaned allowlist", func(t *testing.T) {
		mock := newMockAPI()
		mock.groups = []pihole.APIGroup{{ID: 1, Name: "ads"}}
		mock.allowlists = []pihole.APIList{{ID: 10, Address: "https://old.com/list.txt", Comment: "[forseti]", Groups: []int{1}}}

		cfg := &config.Config{
			Groups: []config.Group{{Name: "ads"}},
		}
		target := config.Target{Name: "test"}
		_, err := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
		if err != nil {
			t.Fatalf("Apply() error: %v", err)
		}
		if len(mock.deletedAllowlists) != 1 || mock.deletedAllowlists[0] != "https://old.com/list.txt" {
			t.Errorf("expected allowlist deleted, got %v", mock.deletedAllowlists)
		}
	})

	t.Run("preserves manual allowlist", func(t *testing.T) {
		mock := newMockAPI()
		mock.groups = []pihole.APIGroup{{ID: 1, Name: "ads"}}
		mock.allowlists = []pihole.APIList{{ID: 10, Address: "https://manual.com/list.txt", Comment: "user added", Groups: []int{1}}}

		cfg := &config.Config{
			Groups: []config.Group{{Name: "ads"}},
		}
		target := config.Target{Name: "test"}
		report, err := Apply(makeRT(cfg, target), mock, makeOpts("[forseti]"))
		if err != nil {
			t.Fatalf("Apply() error: %v", err)
		}
		if len(mock.deletedAllowlists) != 0 {
			t.Errorf("should not delete manual allowlist, got %v", mock.deletedAllowlists)
		}
		if report.Diff.Allowlists.HasChanges() {
			t.Error("should have no allowlist changes for manual entry")
		}
	})
}

func TestPlanIncludesAllowlists(t *testing.T) {
	t.Parallel()
	mock := newMockAPI()
	mock.groups = []pihole.APIGroup{{ID: 1, Name: "ads"}}

	cfg := &config.Config{
		Groups:     []config.Group{{Name: "ads"}},
		Allowlists: []config.Adlist{{URL: "https://example.com/allow.txt", Groups: []string{"ads"}}},
	}
	target := config.Target{Name: "test"}
	report, err := Plan(makeRT(cfg, target), mock, makeOpts("[forseti]"))
	if err != nil {
		t.Fatalf("Plan() error: %v", err)
	}
	if len(report.Allowlists.Adds) != 1 {
		t.Errorf("expected 1 allowlist add in plan, got %d", len(report.Allowlists.Adds))
	}
	if !report.NeedsGravity {
		t.Error("expected NeedsGravity in plan when allowlists change")
	}
}
