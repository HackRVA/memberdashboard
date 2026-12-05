package v1

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/HackRVA/memberserver/datastore/dbstore"
	"github.com/HackRVA/memberserver/models"
	"github.com/gorilla/mux"
)

// ACL sync statuses, as compared against the device's own UID list.
const (
	aclSyncInSync    = "inSync"    // expected and on the device
	aclSyncMissing   = "missing"   // expected but not on the device
	aclSyncExtra     = "extra"     // on the device but not expected
	aclSyncUnchecked = "unchecked" // expected; device list not fetched yet
)

// Why an extra fob is on the device.
const (
	extraInactive = "inactive" // belongs to a member whose membership is inactive
	extraNoAccess = "noAccess" // belongs to an active member without access to this resource
	extraUnknown  = "unknown"  // no member has this fob
)

type aclSyncEntry struct {
	UID    string `json:"uid"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// devicePace spaces out bulk commands so the reader isn't flooded; it matches
// the 2s pacing of the scheduled push/purge jobs.
var devicePace = 2 * time.Second

type aclSyncResponse struct {
	Name              string         `json:"name"`
	LastHeartBeat     time.Time      `json:"lastHeartBeat"`
	DeviceHash        string         `json:"deviceHash"`
	DeviceUserCount   int            `json:"deviceUserCount"`
	ExpectedHash      string         `json:"expectedHash"`
	ExpectedUserCount int            `json:"expectedUserCount"`
	HashMatch         bool           `json:"hashMatch"`
	DeviceListFetched bool           `json:"deviceListFetched"`
	DeviceListUpdated time.Time      `json:"deviceListUpdated"`
	Entries           []aclSyncEntry `json:"entries"`
}

type deviceUIDRequest struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
}

// aclHash matches the hack-rfid firmware's acl_hash(): UIDs are uppercased
// and deduplicated (as the device stores them), sorted, concatenated and
// hashed with DJB2, h = ((h * 33) + byte) & 0xFFFFFFFF.
func aclHash(uids []string) string {
	set := make(map[string]bool, len(uids))
	for _, uid := range uids {
		set[strings.ToUpper(uid)] = true
	}
	sorted := make([]string, 0, len(set))
	for uid := range set {
		sorted = append(sorted, uid)
	}
	sort.Strings(sorted)

	var h uint32 = 5381
	for _, uid := range sorted {
		for i := 0; i < len(uid); i++ {
			h = h*33 + uint32(uid[i])
		}
	}
	return fmt.Sprintf("%08x", h)
}

// aclSyncEntries merges the expected members with the device's UIDs.
// device is nil when the device list hasn't been fetched.
func aclSyncEntries(expected []models.Member, device map[string]bool) []aclSyncEntry {
	entries := []aclSyncEntry{}
	seen := make(map[string]bool)
	for _, m := range expected {
		uid := strings.ToUpper(m.RFID)
		if uid == "" {
			continue
		}
		seen[uid] = true
		status := aclSyncUnchecked
		if device != nil {
			status = aclSyncMissing
			if device[uid] {
				status = aclSyncInSync
			}
		}
		entries = append(entries, aclSyncEntry{UID: uid, Name: m.Name, Status: status})
	}
	for uid := range device {
		if !seen[uid] {
			entries = append(entries, aclSyncEntry{UID: uid, Status: aclSyncExtra})
		}
	}

	// problems first, then by name and uid
	rank := map[string]int{aclSyncMissing: 0, aclSyncExtra: 1, aclSyncInSync: 2, aclSyncUnchecked: 2}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if rank[a.Status] != rank[b.Status] {
			return rank[a.Status] < rank[b.Status]
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.UID < b.UID
	})
	return entries
}

func (rs resourceAPI) lookupResource(w http.ResponseWriter, req *http.Request) (models.Resource, bool) {
	name := mux.Vars(req)["name"]
	if name == "" {
		badRequest(w, "resource name required")
		return models.Resource{}, false
	}
	r, err := rs.db.GetResourceByName(req.Context(), name)
	if err != nil {
		notFound(w, "resource not found")
		return models.Resource{}, false
	}
	return r, true
}

// describeExtra names the owner of a fob that is on the device but not
// expected, and says why it isn't expected.
func (rs resourceAPI) describeExtra(ctx context.Context, e *aclSyncEntry) {
	// RFIDs are stored as lowercase hex
	m, err := rs.db.GetMemberByRFID(ctx, strings.ToLower(e.UID))
	if err != nil || m.Name == "" {
		e.Reason = extraUnknown
		return
	}
	e.Name = m.Name
	if m.Level == uint8(models.Inactive) {
		e.Reason = extraInactive
		return
	}
	// active members with access to this resource are expected, so this one
	// hasn't been given access
	e.Reason = extraNoAccess
}

// syncState builds the comparison between what a resource should have and
// what it last reported.
func (rs resourceAPI) syncState(ctx context.Context, r models.Resource) (aclSyncResponse, error) {
	expected, err := rs.db.GetResourceACLWithMemberInfo(ctx, r)
	if err != nil {
		return aclSyncResponse{}, err
	}

	var uids []string
	for _, m := range expected {
		if m.RFID != "" {
			uids = append(uids, m.RFID)
		}
	}
	expectedHash := aclHash(uids)
	device := dbstore.GetDeviceState(r.Name)

	entries := aclSyncEntries(expected, device.UIDs)
	for i := range entries {
		if entries[i].Status == aclSyncExtra {
			rs.describeExtra(ctx, &entries[i])
		}
	}

	return aclSyncResponse{
		Name:              r.Name,
		LastHeartBeat:     dbstore.GetLastHeartbeat(r),
		DeviceHash:        device.ACLHash,
		DeviceUserCount:   device.UserCount,
		ExpectedHash:      expectedHash,
		ExpectedUserCount: len(uids),
		HashMatch:         device.ACLHash == expectedHash,
		DeviceListFetched: device.UIDs != nil,
		DeviceListUpdated: device.UIDsUpdated,
		Entries:           entries,
	}, nil
}

// ACLSync compares the ACL the server expects a resource to have with what
// the resource last reported.
func (rs resourceAPI) ACLSync(w http.ResponseWriter, req *http.Request) {
	r, found := rs.lookupResource(w, req)
	if !found {
		return
	}

	state, err := rs.syncState(req.Context(), r)
	if err != nil {
		internalServerError(w, err.Error())
		return
	}
	ok(w, state)
}

type bulkResponse struct {
	Count   int `json:"count"`
	Seconds int `json:"seconds"`
}

// FixDevice adds every missing fob (action "addMissing") or removes every
// extra fob (action "removeExtra") on the resource, based on the last fetched
// device list. Commands are sent in the background, devicePace apart.
func (rs resourceAPI) FixDevice(w http.ResponseWriter, req *http.Request) {
	r, found := rs.lookupResource(w, req)
	if !found {
		return
	}

	action := mux.Vars(req)["action"]
	status := map[string]string{"addMissing": aclSyncMissing, "removeExtra": aclSyncExtra}[action]
	if status == "" {
		badRequest(w, "action must be addMissing or removeExtra")
		return
	}

	state, err := rs.syncState(req.Context(), r)
	if err != nil {
		internalServerError(w, err.Error())
		return
	}
	if !state.DeviceListFetched {
		http.Error(w, "the device list hasn't been fetched", http.StatusConflict)
		return
	}

	var todo []aclSyncEntry
	for _, e := range state.Entries {
		if e.Status == status {
			todo = append(todo, e)
		}
	}

	go func() {
		for i, e := range todo {
			if i > 0 {
				time.Sleep(devicePace)
			}
			if status == aclSyncMissing {
				rs.resourcemanager.AddDeviceUID(r, e.UID, e.Name)
			} else {
				rs.resourcemanager.RemoveMember(models.MemberAccess{
					ResourceAddress: r.Address,
					ResourceName:    r.Name,
					RFID:            e.UID,
				})
			}
		}
	}()

	ok(w, bulkResponse{
		Count:   len(todo),
		Seconds: int(devicePace.Seconds()) * len(todo),
	})
}

// FetchDeviceUIDs asks the resource to publish its full UID list.
// The reply arrives over MQTT; poll ACLSync until deviceListFetched is true.
func (rs resourceAPI) FetchDeviceUIDs(w http.ResponseWriter, req *http.Request) {
	r, found := rs.lookupResource(w, req)
	if !found {
		return
	}

	dbstore.ClearDeviceUIDs(r.Name)
	rs.resourcemanager.RequestDeviceUIDs(r)

	ok(w, models.EndpointSuccess{Ack: true})
}

// DeviceUID adds (POST) or removes (DELETE) one UID on the resource itself.
// It doesn't change any member's access in the database.
func (rs resourceAPI) DeviceUID(w http.ResponseWriter, req *http.Request) {
	r, found := rs.lookupResource(w, req)
	if !found {
		return
	}

	var body deviceUIDRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		badRequest(w, err.Error())
		return
	}
	if body.UID == "" {
		badRequest(w, "uid required")
		return
	}

	if req.Method == http.MethodDelete {
		rs.resourcemanager.RemoveMember(models.MemberAccess{
			ResourceAddress: r.Address,
			ResourceName:    r.Name,
			RFID:            body.UID,
		})
	} else {
		rs.resourcemanager.AddDeviceUID(r, body.UID, body.Name)
	}

	ok(w, models.EndpointSuccess{Ack: true})
}
