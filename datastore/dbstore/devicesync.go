package dbstore

import (
	"strings"
	"sync"
	"time"
)

// DeviceState is what a resource has reported about its own ACL over MQTT.
// Like the heartbeat cache, it lives in process memory only.
type DeviceState struct {
	// ACLHash and UserCount come from the device heartbeat.
	ACLHash   string
	UserCount int
	// UIDs is the device's full ACL from a listuids reply.
	// It is nil until a complete list has been received.
	UIDs        map[string]bool
	UIDsUpdated time.Time

	// partial collects listuids chunks until all of them have arrived.
	partial      map[string]bool
	partialTotal int
}

var (
	deviceStateCache = make(map[string]*DeviceState)
	deviceStateMu    sync.Mutex
)

func deviceState(name string) *DeviceState {
	s, ok := deviceStateCache[name]
	if !ok {
		s = &DeviceState{}
		deviceStateCache[name] = s
	}
	return s
}

// RecordDeviceHash stores the ACL hash and user count from a device heartbeat.
func RecordDeviceHash(name string, hash string, userCount int) {
	deviceStateMu.Lock()
	defer deviceStateMu.Unlock()
	s := deviceState(name)
	s.ACLHash = hash
	s.UserCount = userCount
}

// ClearDeviceUIDs forgets the cached device ACL, e.g. before asking for a fresh one.
func ClearDeviceUIDs(name string) {
	deviceStateMu.Lock()
	defer deviceStateMu.Unlock()
	s := deviceState(name)
	s.UIDs = nil
	s.partial = nil
}

// RecordDeviceUIDs stores one chunk of a listuids reply. Part 0 starts a new
// list; the list becomes visible once total UIDs have arrived.
func RecordDeviceUIDs(name string, part int, total int, uids []string) {
	deviceStateMu.Lock()
	defer deviceStateMu.Unlock()
	s := deviceState(name)
	if part == 0 || s.partial == nil {
		s.partial = make(map[string]bool)
	}
	s.partialTotal = total
	for _, uid := range uids {
		s.partial[strings.ToUpper(uid)] = true
	}
	if len(s.partial) >= s.partialTotal {
		s.UIDs = s.partial
		s.UIDsUpdated = time.Now()
		s.partial = nil
	}
}

// RecordDeviceUIDAdded applies an adduser acknowledgement to the cached list.
func RecordDeviceUIDAdded(name string, uid string) {
	deviceStateMu.Lock()
	defer deviceStateMu.Unlock()
	s := deviceState(name)
	if s.UIDs != nil {
		s.UIDs[strings.ToUpper(uid)] = true
	}
}

// RecordDeviceUIDRemoved applies a deletuid acknowledgement to the cached list.
func RecordDeviceUIDRemoved(name string, uid string) {
	deviceStateMu.Lock()
	defer deviceStateMu.Unlock()
	s := deviceState(name)
	if s.UIDs != nil {
		delete(s.UIDs, strings.ToUpper(uid))
	}
}

// RecordDeviceUIDsCleared applies a deletusers acknowledgement to the cached list.
func RecordDeviceUIDsCleared(name string) {
	deviceStateMu.Lock()
	defer deviceStateMu.Unlock()
	s := deviceState(name)
	if s.UIDs != nil {
		s.UIDs = make(map[string]bool)
	}
}

// GetDeviceState returns a copy of what is known about a device's ACL.
func GetDeviceState(name string) DeviceState {
	deviceStateMu.Lock()
	defer deviceStateMu.Unlock()
	s := deviceState(name)
	out := DeviceState{
		ACLHash:     s.ACLHash,
		UserCount:   s.UserCount,
		UIDsUpdated: s.UIDsUpdated,
	}
	if s.UIDs != nil {
		out.UIDs = make(map[string]bool, len(s.UIDs))
		for uid := range s.UIDs {
			out.UIDs[uid] = true
		}
	}
	return out
}
