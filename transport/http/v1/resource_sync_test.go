package v1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HackRVA/memberserver/datastore/dbstore"
	"github.com/HackRVA/memberserver/datastore/in_memory"
	"github.com/HackRVA/memberserver/models"
	"github.com/HackRVA/memberserver/services"
	"github.com/gorilla/mux"
)

func TestACLHash_MatchesFirmware(t *testing.T) {
	// 5ddfb536 is what the firmware's acl_hash() and hackman's DJB2Hash
	// produce for these UIDs. Case and duplicates must not matter.
	got := aclHash([]string{"deadbeef", "0abcdef0", "A1B2C3", "DEADBEEF"})
	if got != "5ddfb536" {
		t.Errorf("aclHash = %s, want 5ddfb536", got)
	}
	if got := aclHash(nil); got != "00001505" {
		t.Errorf("aclHash(empty) = %s, want 00001505", got)
	}
}

func TestACLSyncEntries(t *testing.T) {
	expected := []models.Member{
		{Name: "Bob", RFID: "bbbb"},
		{Name: "Ada", RFID: "AAAA"},
		{Name: "No Fob", RFID: ""},
	}

	t.Run("device list not fetched", func(t *testing.T) {
		got := aclSyncEntries(expected, nil)
		want := []aclSyncEntry{
			{UID: "AAAA", Name: "Ada", Status: aclSyncUnchecked},
			{UID: "BBBB", Name: "Bob", Status: aclSyncUnchecked},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, want %+v", got, want)
		}
	})

	t.Run("diff against device", func(t *testing.T) {
		device := map[string]bool{"AAAA": true, "CCCC": true}
		got := aclSyncEntries(expected, device)
		want := []aclSyncEntry{
			{UID: "BBBB", Name: "Bob", Status: aclSyncMissing},
			{UID: "CCCC", Status: aclSyncExtra},
			{UID: "AAAA", Name: "Ada", Status: aclSyncInSync},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, want %+v", got, want)
		}
	})
}

// aclStore serves a fixed resource and ACL, and members looked up by RFID.
type aclStore struct {
	resourceNameStore
	acl    []models.Member
	byRFID map[string]models.Member
}

func (s *aclStore) GetResourceACLWithMemberInfo(ctx context.Context, r models.Resource) ([]models.Member, error) {
	return s.acl, nil
}

func (s *aclStore) GetMemberByRFID(ctx context.Context, rfid string) (models.Member, error) {
	m, found := s.byRFID[rfid]
	if !found {
		return models.Member{}, errNotFoundStub
	}
	return m, nil
}

// recordingResourceManager records device commands; other methods are unused.
type recordingResourceManager struct {
	services.Resource
	mu        sync.Mutex
	requested []string
	added     []string
	removed   []string
}

func (m *recordingResourceManager) RequestDeviceUIDs(r models.Resource) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requested = append(m.requested, r.Name)
}

func (m *recordingResourceManager) AddDeviceUID(r models.Resource, uid string, name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.added = append(m.added, uid+":"+name)
}

func (m *recordingResourceManager) RemoveMember(ma models.MemberAccess) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removed = append(m.removed, ma.ResourceName+":"+ma.RFID)
}

// commands waits for n device commands and returns them.
func (m *recordingResourceManager) commands(t *testing.T, n int) (added, removed []string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		m.mu.Lock()
		added, removed = append([]string{}, m.added...), append([]string{}, m.removed...)
		m.mu.Unlock()
		if len(added)+len(removed) >= n || time.Now().After(deadline) {
			return added, removed
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func newSyncAPI(name string, acl []models.Member) (resourceAPI, *recordingResourceManager) {
	rm := &recordingResourceManager{}
	return resourceAPI{
		db: &aclStore{
			resourceNameStore: resourceNameStore{
				In_memory: &in_memory.In_memory{},
				resource:  models.Resource{Name: name, Address: "10.0.0.5"},
			},
			acl: acl,
		},
		resourcemanager: rm,
	}, rm
}

func syncRequest(method, name, body string) *http.Request {
	req := httptest.NewRequest(method, "/api/resource/"+name+"/aclsync", strings.NewReader(body))
	return mux.SetURLVars(req, map[string]string{"name": name})
}

func TestACLSync(t *testing.T) {
	name := "syncdoor"
	acl := []models.Member{{Name: "Ada", RFID: "aaaa"}, {Name: "Bob", RFID: "bbbb"}}
	api, _ := newSyncAPI(name, acl)

	dbstore.RecordDeviceHash(name, aclHash([]string{"AAAA", "BBBB"}), 2)
	dbstore.ClearDeviceUIDs(name)

	rec := httptest.NewRecorder()
	api.ACLSync(rec, syncRequest(http.MethodGet, name, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}

	var got aclSyncResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.HashMatch || got.ExpectedUserCount != 2 || got.DeviceUserCount != 2 {
		t.Errorf("got %+v, want matching hash and 2 users each", got)
	}
	if got.DeviceListFetched || len(got.Entries) != 2 {
		t.Errorf("got fetched=%v entries=%d, want unfetched with 2 entries", got.DeviceListFetched, len(got.Entries))
	}

	// once the device reports an extra UID the hash no longer matches
	dbstore.RecordDeviceHash(name, aclHash([]string{"AAAA", "BBBB", "CCCC"}), 3)
	dbstore.RecordDeviceUIDs(name, 0, 3, []string{"AAAA", "BBBB", "CCCC"})

	rec = httptest.NewRecorder()
	api.ACLSync(rec, syncRequest(http.MethodGet, name, ""))
	got = aclSyncResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.HashMatch || !got.DeviceListFetched {
		t.Errorf("got hashMatch=%v fetched=%v, want mismatch and fetched", got.HashMatch, got.DeviceListFetched)
	}
	if len(got.Entries) != 3 || got.Entries[0].UID != "CCCC" || got.Entries[0].Status != aclSyncExtra {
		t.Errorf("entries = %+v, want CCCC extra first", got.Entries)
	}
}

func TestACLSync_DescribesExtraFobs(t *testing.T) {
	name := "extradoor"
	api, _ := newSyncAPI(name, nil)
	api.db.(*aclStore).byRFID = map[string]models.Member{
		"aaaa": {Name: "Ina Active", Level: uint8(models.Inactive)},
		"bbbb": {Name: "Al Standard", Level: uint8(models.Standard)},
	}
	dbstore.RecordDeviceUIDs(name, 0, 3, []string{"AAAA", "BBBB", "CCCC"})

	rec := httptest.NewRecorder()
	api.ACLSync(rec, syncRequest(http.MethodGet, name, ""))
	var got aclSyncResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}

	want := map[string]aclSyncEntry{
		"AAAA": {UID: "AAAA", Name: "Ina Active", Status: aclSyncExtra, Reason: extraInactive},
		"BBBB": {UID: "BBBB", Name: "Al Standard", Status: aclSyncExtra, Reason: extraNoAccess},
		"CCCC": {UID: "CCCC", Status: aclSyncExtra, Reason: extraUnknown},
	}
	if len(got.Entries) != len(want) {
		t.Fatalf("entries = %+v", got.Entries)
	}
	for _, e := range got.Entries {
		if e != want[e.UID] {
			t.Errorf("entry %s = %+v, want %+v", e.UID, e, want[e.UID])
		}
	}
}

func fixRequest(name, action string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/api/resource/"+name+"/aclsync/fix/"+action, nil)
	return mux.SetURLVars(req, map[string]string{"name": name, "action": action})
}

func TestFixDevice(t *testing.T) {
	devicePace = 0
	defer func() { devicePace = 2 * time.Second }()

	name := "fixdoor"
	acl := []models.Member{{Name: "Ada", RFID: "aaaa"}, {Name: "Bob", RFID: "bbbb"}}

	t.Run("needs a fetched device list", func(t *testing.T) {
		api, _ := newSyncAPI(name, acl)
		dbstore.ClearDeviceUIDs(name)

		rec := httptest.NewRecorder()
		api.FixDevice(rec, fixRequest(name, "addMissing"))
		if rec.Code != http.StatusConflict {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusConflict)
		}
	})

	t.Run("rejects unknown actions", func(t *testing.T) {
		api, _ := newSyncAPI(name, acl)
		rec := httptest.NewRecorder()
		api.FixDevice(rec, fixRequest(name, "nuke"))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
		}
	})

	for _, tc := range []struct {
		action      string
		wantAdded   []string
		wantRemoved []string
	}{
		{"addMissing", []string{"BBBB:Bob"}, []string{}},
		{"removeExtra", []string{}, []string{name + ":CCCC", name + ":DDDD"}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			api, rm := newSyncAPI(name, acl)
			dbstore.RecordDeviceUIDs(name, 0, 3, []string{"AAAA", "CCCC", "DDDD"})

			rec := httptest.NewRecorder()
			api.FixDevice(rec, fixRequest(name, tc.action))
			var got bulkResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("status %d body %s", rec.Code, rec.Body)
			}
			n := len(tc.wantAdded) + len(tc.wantRemoved)
			if got.Count != n {
				t.Errorf("count = %d, want %d", got.Count, n)
			}

			added, removed := rm.commands(t, n)
			sort.Strings(removed)
			if !reflect.DeepEqual(added, tc.wantAdded) || !reflect.DeepEqual(removed, tc.wantRemoved) {
				t.Errorf("added = %v removed = %v, want %v %v", added, removed, tc.wantAdded, tc.wantRemoved)
			}
		})
	}
}

func TestACLSync_NotFound(t *testing.T) {
	api := resourceAPI{db: &resourceNameStore{In_memory: &in_memory.In_memory{}, err: errNotFoundStub}}

	rec := httptest.NewRecorder()
	api.ACLSync(rec, syncRequest(http.MethodGet, "ghost", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestFetchDeviceUIDs_ClearsCacheAndRequests(t *testing.T) {
	name := "fetchdoor"
	api, rm := newSyncAPI(name, nil)
	dbstore.RecordDeviceUIDs(name, 0, 1, []string{"AAAA"})

	rec := httptest.NewRecorder()
	api.FetchDeviceUIDs(rec, syncRequest(http.MethodPost, name, ""))

	if rec.Code != http.StatusOK || len(rm.requested) != 1 || rm.requested[0] != name {
		t.Errorf("status = %d requested = %v", rec.Code, rm.requested)
	}
	if dbstore.GetDeviceState(name).UIDs != nil {
		t.Error("stale device list should be cleared before a fetch")
	}
}

func TestDeviceUID(t *testing.T) {
	name := "uiddoor"
	api, rm := newSyncAPI(name, nil)

	rec := httptest.NewRecorder()
	api.DeviceUID(rec, syncRequest(http.MethodPost, name, `{"uid":"AAAA","name":"Ada"}`))
	rec2 := httptest.NewRecorder()
	api.DeviceUID(rec2, syncRequest(http.MethodDelete, name, `{"uid":"CCCC"}`))
	rec3 := httptest.NewRecorder()
	api.DeviceUID(rec3, syncRequest(http.MethodPost, name, `{"uid":""}`))

	if rec.Code != http.StatusOK || rec2.Code != http.StatusOK {
		t.Errorf("status = %d, %d, want 200s", rec.Code, rec2.Code)
	}
	if rec3.Code != http.StatusBadRequest {
		t.Errorf("empty uid status = %d, want 400", rec3.Code)
	}
	if !reflect.DeepEqual(rm.added, []string{"AAAA:Ada"}) || !reflect.DeepEqual(rm.removed, []string{name + ":CCCC"}) {
		t.Errorf("added = %v removed = %v", rm.added, rm.removed)
	}
}
