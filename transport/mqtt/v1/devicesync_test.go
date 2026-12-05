package v1_test

import (
	"strings"
	"testing"

	"github.com/HackRVA/memberserver/datastore/dbstore"
	"github.com/HackRVA/memberserver/datastore/in_memory"
	"github.com/HackRVA/memberserver/models"
	v1 "github.com/HackRVA/memberserver/transport/mqtt/v1"
)

type fakeMessage struct {
	topic   string
	payload string
}

func (m fakeMessage) Duplicate() bool   { return false }
func (m fakeMessage) Qos() byte         { return 0 }
func (m fakeMessage) Retained() bool    { return false }
func (m fakeMessage) Topic() string     { return m.topic }
func (m fakeMessage) MessageID() uint16 { return 0 }
func (m fakeMessage) Payload() []byte   { return []byte(m.payload) }
func (m fakeMessage) Ack()              {}

func TestHeartbeatRecordsDeviceHash(t *testing.T) {
	rm := v1.New(&stubMQTTServer{}, &in_memory.In_memory{}, slackNotifier{})

	rm.OnHeartBeatHandler(nil, fakeMessage{
		topic:   "hbdoor/sync",
		payload: `{"type":"heartbeat","time":1,"hostname":"hbdoor","totusers":2,"aclhash":"deadbeef"}`,
	})

	got := dbstore.GetDeviceState("hbdoor")
	if got.ACLHash != "deadbeef" || got.UserCount != 2 {
		t.Errorf("state = %+v, want hash deadbeef, 2 users", got)
	}
}

func TestReceiveHandlerRecordsListUIDs(t *testing.T) {
	rm := v1.New(&stubMQTTServer{}, &in_memory.In_memory{}, slackNotifier{})
	dbstore.ClearDeviceUIDs("listdoor")

	rm.ReceiveHandler(nil, fakeMessage{
		topic:   "listdoor/send",
		payload: `{"cmd":"listuids","totusers":2,"part":0,"offset":0,"count":2,"uids":["AA","bb"]}`,
	})
	rm.ReceiveHandler(nil, fakeMessage{
		topic:   "listdoor/send",
		payload: `{"cmd":"deletuid","uid":"aa"}`,
	})

	got := dbstore.GetDeviceState("listdoor").UIDs
	if len(got) != 1 || !got["BB"] {
		t.Errorf("UIDs = %v, want only BB", got)
	}
}

func TestRequestDeviceUIDs(t *testing.T) {
	rm := v1.New(&stubMQTTServer{}, &in_memory.In_memory{}, slackNotifier{})
	pub = []string{}

	rm.RequestDeviceUIDs(models.Resource{Name: "frontdoor", Address: "10.0.0.5"})

	if len(pub) != 1 || !strings.HasPrefix(pub[0], "frontdoor/cmd") ||
		!strings.Contains(pub[0], `listuids`) || !strings.Contains(pub[0], `10.0.0.5`) {
		t.Errorf("published %v, want a listuids command to frontdoor/cmd", pub)
	}
	pub = []string{}
}

func TestAddDeviceUID(t *testing.T) {
	rm := v1.New(&stubMQTTServer{}, &in_memory.In_memory{}, slackNotifier{})
	pub = []string{}

	rm.AddDeviceUID(models.Resource{Name: "frontdoor"}, "ABCD1234", "Ada")

	if len(pub) != 1 || !strings.HasPrefix(pub[0], "frontdoor/cmd") ||
		!strings.Contains(pub[0], `adduser`) || !strings.Contains(pub[0], `ABCD1234`) {
		t.Errorf("published %v, want an adduser command for ABCD1234", pub)
	}
	pub = []string{}
}
