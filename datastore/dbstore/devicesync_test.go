package dbstore

import "testing"

func TestRecordDeviceUIDs_ChunksBecomeVisibleWhenComplete(t *testing.T) {
	name := "test-chunks"
	ClearDeviceUIDs(name)

	RecordDeviceUIDs(name, 0, 3, []string{"aa", "bb"})
	if got := GetDeviceState(name).UIDs; got != nil {
		t.Fatalf("partial list should not be visible, got %v", got)
	}

	RecordDeviceUIDs(name, 1, 3, []string{"cc"})
	got := GetDeviceState(name).UIDs
	if len(got) != 3 || !got["AA"] || !got["BB"] || !got["CC"] {
		t.Fatalf("UIDs = %v, want AA BB CC", got)
	}
}

func TestRecordDeviceUIDs_EmptyACL(t *testing.T) {
	name := "test-empty"
	ClearDeviceUIDs(name)

	RecordDeviceUIDs(name, 0, 0, nil)
	got := GetDeviceState(name).UIDs
	if got == nil || len(got) != 0 {
		t.Fatalf("UIDs = %v, want empty non-nil map", got)
	}
}

func TestRecordDeviceUIDs_Acks(t *testing.T) {
	name := "test-acks"
	ClearDeviceUIDs(name)

	// acks before a list is fetched are ignored
	RecordDeviceUIDAdded(name, "aa")
	if GetDeviceState(name).UIDs != nil {
		t.Fatal("ack before fetch should not create a list")
	}

	RecordDeviceUIDs(name, 0, 1, []string{"AA"})
	RecordDeviceUIDAdded(name, "bb")
	RecordDeviceUIDRemoved(name, "aa")
	got := GetDeviceState(name).UIDs
	if len(got) != 1 || !got["BB"] {
		t.Fatalf("UIDs = %v, want only BB", got)
	}

	RecordDeviceUIDsCleared(name)
	if got := GetDeviceState(name).UIDs; got == nil || len(got) != 0 {
		t.Fatalf("UIDs = %v, want empty after clear", got)
	}
}

func TestGetDeviceState_ReturnsCopy(t *testing.T) {
	name := "test-copy"
	RecordDeviceUIDs(name, 0, 1, []string{"AA"})

	GetDeviceState(name).UIDs["ZZ"] = true
	if GetDeviceState(name).UIDs["ZZ"] {
		t.Fatal("mutating the returned map changed the cache")
	}
}
