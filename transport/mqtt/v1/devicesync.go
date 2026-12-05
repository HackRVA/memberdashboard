package v1

import (
	"encoding/json"
	"strings"

	config "github.com/HackRVA/memberserver/configs"
	"github.com/HackRVA/memberserver/datastore/dbstore"
	"github.com/HackRVA/memberserver/models"
)

const commandListUIDs = "listuids"

// deviceReply is the subset of hack-rfid command replies used to track a device's ACL.
type deviceReply struct {
	Cmd      string   `json:"cmd"`
	TotUsers int      `json:"totusers"`
	Part     int      `json:"part"`
	UIDs     []string `json:"uids"`
	UID      string   `json:"uid"`
}

// resourceNameFromTopic turns "<name>/send" into "<name>".
func resourceNameFromTopic(topic string) string {
	if i := strings.LastIndex(topic, "/"); i >= 0 {
		return topic[:i]
	}
	return topic
}

// handleDeviceReply records command replies that describe the device's ACL.
// It returns false for any other message.
func handleDeviceReply(topic string, payload []byte) bool {
	var reply deviceReply
	if err := json.Unmarshal(payload, &reply); err != nil {
		return false
	}

	name := resourceNameFromTopic(topic)
	switch reply.Cmd {
	case commandListUIDs:
		dbstore.RecordDeviceUIDs(name, reply.Part, reply.TotUsers, reply.UIDs)
	case commandAddUser:
		dbstore.RecordDeviceUIDAdded(name, reply.UID)
	case commandDeleteUID:
		dbstore.RecordDeviceUIDRemoved(name, reply.UID)
	case "deletusers":
		dbstore.RecordDeviceUIDsCleared(name)
	default:
		return false
	}
	return true
}

// RequestDeviceUIDs asks a device to publish its full ACL.
func (v1 mqttHandler) RequestDeviceUIDs(r models.Resource) {
	b, _ := json.Marshal(models.MQTTRequest{
		Command: commandListUIDs,
		Address: r.Address,
	})
	v1.mqtt.Publish(config.Get().MQTTBrokerAddress, r.Name+"/cmd", string(b))
}

// AddDeviceUID adds a single UID to one device.
func (v1 mqttHandler) AddDeviceUID(r models.Resource, uid string, name string) {
	b, _ := json.Marshal(&models.MemberRequest{
		ResourceAddress: r.Address,
		Command:         commandAddUser,
		UserName:        name,
		RFID:            uid,
		AccessType:      1,
		ValidUntil:      2208988800, // Jan 1, 2040
	})
	v1.mqtt.Publish(config.Get().MQTTBrokerAddress, r.Name+"/cmd", string(b))
}
