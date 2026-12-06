// resourcedummy emulates the hack-rfid pico firmware's MQTT contract
// (see src/event.c in the hack-rfid firmware) so the member server can be tested
// without real hardware.
//
// It subscribes to <name>/cmd and publishes:
//   - boot, access events, and command responses on <name>/send
//   - heartbeats on <name>/sync
//
// Type an RFID uid on stdin (followed by enter) to simulate a badge swipe.
package main

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	log "github.com/sirupsen/logrus"
)

// deviceConfig mirrors the firmware's config struct (config.c) with the
// same JSON keys and defaults so getconf/updateconf behave identically.
type deviceConfig struct {
	ReaderType        string `json:"READER_TYPE"`
	KeypadEnabled     bool   `json:"KEYPAD_ENABLED"`
	ScanCooldownMS    int    `json:"SCAN_COOLDOWN_MS"`
	RelayPin          int    `json:"RELAY_PIN"`
	RelayDuration     int    `json:"RELAY_DURATION"`
	WifiSSID          string `json:"WIFI_SSID"`
	WifiPassword      string `json:"WIFI_PASSWORD"`
	MQTTBroker        string `json:"MQTT_BROKER"`
	MQTTPort          int    `json:"MQTT_PORT"`
	MQTTUser          string `json:"MQTT_USER"`
	MQTTPassword      string `json:"MQTT_PASSWORD"`
	MQTTTopicPrefix   string `json:"MQTT_TOPIC_PREFIX"`
	MQTTClientID      string `json:"MQTT_CLIENT_ID"`
	HeartbeatInterval int    `json:"MQTT_HEARTBEAT_INTERVAL"`
	ReconnectInterval int    `json:"MQTT_RECONNECT_INTERVAL"`
	MainSleepInterval int    `json:"MAIN_SLEEP_INTERVAL"`
	DoorName          string `json:"DOOR_NAME"`
	Hostname          string `json:"HOSTNAME"`
	DebugPrints       bool   `json:"DEBUG_PRINTS"`
	MFRC522SPIID      int    `json:"MFRC522_SPI_ID"`
	MFRC522SCK        int    `json:"MFRC522_SCK"`
	MFRC522MISO       int    `json:"MFRC522_MISO"`
	MFRC522MOSI       int    `json:"MFRC522_MOSI"`
	MFRC522CS         int    `json:"MFRC522_CS"`
	MFRC522RST        int    `json:"MFRC522_RST"`
	WiegandD0Pin      int    `json:"WIEGAND_D0_PIN"`
	WiegandD1Pin      int    `json:"WIEGAND_D1_PIN"`
	WiegandLEDPin     int    `json:"WIEGAND_LED_PIN"`
	WiegandLEDErrPin  int    `json:"WIEGAND_LED_ERR_PIN"`
	WiegandBuzzerPin  int    `json:"WIEGAND_BUZZER_PIN"`
}

func defaultConfig() *deviceConfig {
	return &deviceConfig{
		ReaderType:        "wiegand",
		ScanCooldownMS:    5000,
		RelayPin:          15,
		RelayDuration:     5,
		MQTTPort:          1883,
		MQTTTopicPrefix:   "frontdoor",
		HeartbeatInterval: 60,
		ReconnectInterval: 60000,
		MainSleepInterval: 50,
		DebugPrints:       true,
		MFRC522SPIID:      0,
		MFRC522SCK:        2,
		MFRC522MISO:       4,
		MFRC522MOSI:       3,
		MFRC522CS:         1,
		MFRC522RST:        0,
		WiegandD0Pin:      5,
		WiegandD1Pin:      6,
		WiegandLEDPin:     10,
		WiegandLEDErrPin:  8,
		WiegandBuzzerPin:  9,
	}
}

// accessList mirrors acl.c: uids are stored uppercase and deduplicated,
// and the hash is djb2 over the sorted uids rendered as 8 hex chars.
type accessList struct {
	mu   sync.Mutex
	uids []string
}

func normalizeUID(uid string) string {
	return strings.ToUpper(uid)
}

func (a *accessList) append(uid string) {
	norm := normalizeUID(uid)
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, u := range a.uids {
		if u == norm {
			return
		}
	}
	a.uids = append(a.uids, norm)
}

func (a *accessList) remove(uid string) {
	norm := normalizeUID(uid)
	a.mu.Lock()
	defer a.mu.Unlock()
	kept := a.uids[:0]
	for _, u := range a.uids {
		if u != norm {
			kept = append(kept, u)
		}
	}
	a.uids = kept
}

func (a *accessList) clear() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.uids = nil
}

func (a *accessList) has(uid string) bool {
	norm := normalizeUID(uid)
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, u := range a.uids {
		if u == norm {
			return true
		}
	}
	return false
}

func (a *accessList) list() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string{}, a.uids...)
}

func (a *accessList) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.uids)
}

func (a *accessList) hash() string {
	sorted := a.list()
	sort.Strings(sorted)

	var h uint32 = 5381
	for _, s := range sorted {
		for i := 0; i < len(s); i++ {
			h = h*33 + uint32(s[i])
		}
	}
	return fmt.Sprintf("%08x", h)
}

// outgoing message shapes -- field order matches the firmware's json_builder calls

type bootMsg struct {
	Type     string `json:"type"`
	DoorIP   string `json:"doorip"`
	Hostname string `json:"hostname"`
	Uptime   uint32 `json:"uptime"`
}

type heartbeatMsg struct {
	Type     string `json:"type"`
	Time     int64  `json:"time"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
	Uptime   uint32 `json:"uptime"`
	TotUsers int    `json:"totusers"`
	ACLHash  string `json:"aclhash"`
}

type accessMsg struct {
	Type     string `json:"type"`
	Time     int64  `json:"time"`
	Access   string `json:"access"`
	IsKnown  string `json:"isKnown"`
	UID      string `json:"uid"`
	Username string `json:"username"`
	Door     string `json:"door"`
	DoorIP   string `json:"doorip"`
	Hostname string `json:"hostname"`
}

type userRecord struct {
	Cmd        string `json:"cmd"`
	UID        string `json:"uid"`
	User       string `json:"user"`
	AccType    int    `json:"acctype"`
	ValidSince int    `json:"validsince"`
	ValidUntil int    `json:"validuntil"`
	DoorIP     string `json:"doorip"`
	Hostname   string `json:"hostname"`
}

type userfileSummary struct {
	Cmd      string `json:"cmd"`
	TotUsers int    `json:"totusers"`
	DoorIP   string `json:"doorip"`
	Hostname string `json:"hostname"`
}

type listUIDsMsg struct {
	Cmd      string   `json:"cmd"`
	TotUsers int      `json:"totusers"`
	Part     int      `json:"part"`
	Offset   int      `json:"offset"`
	Count    int      `json:"count"`
	UIDs     []string `json:"uids"`
	DoorIP   string   `json:"doorip"`
	Hostname string   `json:"hostname"`
}

type cmdAck struct {
	Cmd      string `json:"cmd"`
	DoorIP   string `json:"doorip"`
	Hostname string `json:"hostname"`
}

type deleteUIDAck struct {
	Cmd      string `json:"cmd"`
	UID      string `json:"uid"`
	DoorIP   string `json:"doorip"`
	Hostname string `json:"hostname"`
}

type addUsersAck struct {
	Cmd      string `json:"cmd"`
	TotUsers int    `json:"totusers"`
	Added    int    `json:"added"`
	DoorIP   string `json:"doorip"`
	Hostname string `json:"hostname"`
}

type getConfAck struct {
	Cmd      string        `json:"cmd"`
	DoorIP   string        `json:"doorip"`
	Hostname string        `json:"hostname"`
	Config   *deviceConfig `json:"config"`
}

type aclHashAck struct {
	Cmd      string `json:"cmd"`
	Hash     string `json:"hash"`
	TotUsers int    `json:"totusers"`
	DoorIP   string `json:"doorip"`
	Hostname string `json:"hostname"`
}

// command is the incoming shape on <name>/cmd. Pointers distinguish
// missing fields so defaults match the firmware (event.c).
type command struct {
	Cmd        string          `json:"cmd"`
	DoorIP     string          `json:"doorip"`
	UID        string          `json:"uid"`
	User       *string         `json:"user"`
	AccType    *int            `json:"acctype"`
	ValidSince *int            `json:"validsince"`
	ValidUntil *int            `json:"validuntil"`
	UIDs       []string        `json:"uids"`
	Config     json.RawMessage `json:"config"`
}

// listuidsChunk matches LISTUIDS_CHUNK in event.c
const listuidsChunk = 150

type device struct {
	mu       sync.Mutex
	cfg      *deviceConfig
	acl      *accessList
	client   mqtt.Client
	bootTime time.Time
	ip       string

	heartbeatStarted bool
	lastHeartbeat    time.Time
}

func (d *device) config() deviceConfig {
	d.mu.Lock()
	defer d.mu.Unlock()
	return *d.cfg
}

func (d *device) uptime() uint32 {
	return uint32(time.Since(d.bootTime).Seconds())
}

func (d *device) publish(payload interface{}) {
	d.publishTo("send", payload)
}

func (d *device) publishSync(payload interface{}) {
	d.publishTo("sync", payload)
}

func (d *device) publishTo(suffix string, payload interface{}) {
	cfg := d.config()
	topic := cfg.MQTTTopicPrefix + "/" + suffix
	b, err := json.Marshal(payload)
	if err != nil {
		log.Errorf("marshal error: %s", err)
		return
	}
	log.Debugf("publish %s: %s", topic, b)
	d.client.Publish(topic, 0, false, b)
}

func (d *device) publishBoot() {
	cfg := d.config()
	d.publish(bootMsg{
		Type:     "boot",
		DoorIP:   d.ip,
		Hostname: cfg.Hostname,
		Uptime:   d.uptime(),
	})
}

func (d *device) publishHeartbeat() {
	cfg := d.config()
	d.publishSync(heartbeatMsg{
		Type:     "heartbeat",
		Time:     time.Now().Unix(),
		IP:       d.ip,
		Hostname: cfg.Hostname,
		Uptime:   d.uptime(),
		TotUsers: d.acl.count(),
		ACLHash:  d.acl.hash(),
	})
}

func (d *device) publishAccess(uid string, isKnown bool, accessType string) {
	cfg := d.config()
	uidLower := strings.ToLower(uid)
	isKnownStr := "false"
	if isKnown {
		isKnownStr = "true"
	}
	d.publish(accessMsg{
		Type:     "access",
		Time:     time.Now().Unix(),
		Access:   accessType,
		IsKnown:  isKnownStr,
		UID:      uidLower,
		Username: uidLower,
		Door:     cfg.DoorName,
		DoorIP:   d.ip,
		Hostname: cfg.Hostname,
	})
}

// swipe simulates a badge scan (door.c door_on_grant/door_on_deny)
func (d *device) swipe(uid string) {
	if d.acl.has(uid) {
		log.Infof("[door] Granted: %s", uid)
		d.publishAccess(uid, true, "Granted")
		return
	}
	log.Infof("[door] Denied: %s", uid)
	d.publishAccess(uid, false, "Denied")
}

func (d *device) cmdGetUserList() {
	cfg := d.config()
	for _, uid := range d.acl.list() {
		d.publish(userRecord{
			Cmd:        "userfile",
			UID:        uid,
			User:       uid,
			AccType:    1,
			ValidSince: 0,
			ValidUntil: 0,
			DoorIP:     d.ip,
			Hostname:   cfg.Hostname,
		})
	}
	d.publish(userfileSummary{
		Cmd:      "userfile",
		TotUsers: d.acl.count(),
		DoorIP:   d.ip,
		Hostname: cfg.Hostname,
	})
}

func (d *device) cmdListUIDs() {
	cfg := d.config()
	uids := d.acl.list()
	total := len(uids)
	offset := 0
	part := 0

	for offset < total || total == 0 {
		end := offset + listuidsChunk
		if end > total {
			end = total
		}
		chunk := make([]string, 0, end-offset)
		chunk = append(chunk, uids[offset:end]...)
		d.publish(listUIDsMsg{
			Cmd:      "listuids",
			TotUsers: total,
			Part:     part,
			Offset:   offset,
			Count:    end - offset,
			UIDs:     chunk,
			DoorIP:   d.ip,
			Hostname: cfg.Hostname,
		})
		offset = end
		part++

		// handle empty ACL -- send one message with empty array
		if total == 0 {
			break
		}
	}
}

func (d *device) cmdOpenDoor() {
	cfg := d.config()
	log.Infof("[door] opening door")
	d.publishAccess("remote", true, "Granted")
	d.publish(cmdAck{Cmd: "opendoor", DoorIP: d.ip, Hostname: cfg.Hostname})
}

func (d *device) cmdDeleteUID(cmd command) {
	cfg := d.config()
	d.acl.remove(cmd.UID)
	d.publish(deleteUIDAck{
		Cmd:      "deletuid",
		UID:      cmd.UID,
		DoorIP:   d.ip,
		Hostname: cfg.Hostname,
	})
}

func (d *device) cmdDeleteUsers() {
	cfg := d.config()
	d.acl.clear()
	d.publish(cmdAck{Cmd: "deletusers", DoorIP: d.ip, Hostname: cfg.Hostname})
}

func (d *device) cmdAddUser(cmd command) {
	cfg := d.config()
	d.acl.append(cmd.UID)

	user := cmd.UID
	if cmd.User != nil {
		user = *cmd.User
	}
	accType := 1
	if cmd.AccType != nil {
		accType = *cmd.AccType
	}
	validSince := 0
	if cmd.ValidSince != nil {
		validSince = *cmd.ValidSince
	}
	validUntil := 0
	if cmd.ValidUntil != nil {
		validUntil = *cmd.ValidUntil
	}

	d.publish(userRecord{
		Cmd:        "adduser",
		UID:        normalizeUID(cmd.UID),
		User:       user,
		AccType:    accType,
		ValidSince: validSince,
		ValidUntil: validUntil,
		DoorIP:     d.ip,
		Hostname:   cfg.Hostname,
	})
}

func (d *device) cmdAddUsers(cmd command) {
	cfg := d.config()
	added := 0
	for _, uid := range cmd.UIDs {
		d.acl.append(uid)
		added++
	}
	d.publish(addUsersAck{
		Cmd:      "addusers",
		TotUsers: d.acl.count(),
		Added:    added,
		DoorIP:   d.ip,
		Hostname: cfg.Hostname,
	})
}

func (d *device) cmdGetConf() {
	cfg := d.config()
	d.publish(getConfAck{
		Cmd:      "getconf",
		DoorIP:   d.ip,
		Hostname: cfg.Hostname,
		Config:   &cfg,
	})
}

func (d *device) cmdUpdateConf(cmd command) {
	d.mu.Lock()
	if len(cmd.Config) > 0 {
		if err := json.Unmarshal(cmd.Config, d.cfg); err != nil {
			log.Errorf("updateconf: %s", err)
		}
	}
	d.mu.Unlock()

	cfg := d.config()
	d.publish(cmdAck{Cmd: "updateconf", DoorIP: d.ip, Hostname: cfg.Hostname})
}

func (d *device) cmdACLHash() {
	cfg := d.config()
	d.publish(aclHashAck{
		Cmd:      "aclhash",
		Hash:     d.acl.hash(),
		TotUsers: d.acl.count(),
		DoorIP:   d.ip,
		Hostname: cfg.Hostname,
	})
}

// onMessage mirrors on_mqtt_message in event.c
func (d *device) onMessage(client mqtt.Client, msg mqtt.Message) {
	var cmd command
	if err := json.Unmarshal(msg.Payload(), &cmd); err != nil {
		log.Infof("[event] Invalid JSON: %s", msg.Payload())
		return
	}

	if cmd.Cmd == "" {
		return
	}

	// doorip filtering -- ignore commands targeted at another device
	if cmd.DoorIP != "" && cmd.DoorIP != d.ip {
		return
	}

	log.Infof("[event] Command: %s", cmd.Cmd)

	switch cmd.Cmd {
	case "getuserlist":
		d.cmdGetUserList()
	case "listuids":
		d.cmdListUIDs()
	case "opendoor":
		d.cmdOpenDoor()
	case "deletuid", "removeuser":
		d.cmdDeleteUID(cmd)
	case "deletusers":
		d.cmdDeleteUsers()
	case "adduser":
		d.cmdAddUser(cmd)
	case "addusers":
		d.cmdAddUsers(cmd)
	case "getconf":
		d.cmdGetConf()
	case "updateconf":
		d.cmdUpdateConf(cmd)
	case "aclhash":
		d.cmdACLHash()
	default:
		log.Infof("[event] Unknown command: %s", cmd.Cmd)
	}
}

func (d *device) onConnect(client mqtt.Client) {
	cfg := d.config()
	topic := cfg.MQTTTopicPrefix + "/cmd"
	if token := client.Subscribe(topic, 0, d.onMessage); token.Wait() && token.Error() != nil {
		log.Errorf("subscribe failed: %s", token.Error())
		return
	}

	d.publishBoot()

	d.mu.Lock()
	d.heartbeatStarted = false
	d.mu.Unlock()

	log.Infof("[event] MQTT ready, subscribed to %s", topic)
}

// runHeartbeat mirrors the heartbeat portion of event_run in event.c
func (d *device) runHeartbeat() {
	for range time.Tick(250 * time.Millisecond) {
		if !d.client.IsConnected() {
			continue
		}
		cfg := d.config()
		if cfg.HeartbeatInterval <= 0 {
			continue
		}

		d.mu.Lock()
		if !d.heartbeatStarted {
			d.lastHeartbeat = time.Now()
			d.heartbeatStarted = true
			d.mu.Unlock()
			continue
		}
		due := time.Since(d.lastHeartbeat) >= time.Duration(cfg.HeartbeatInterval)*time.Second
		if due {
			d.lastHeartbeat = time.Now()
		}
		d.mu.Unlock()

		if due {
			d.publishHeartbeat()
		}
	}
}

func localIP() string {
	addrs, err := net.InterfaceAddrs()
	if err == nil {
		for _, addr := range addrs {
			if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() && ipnet.IP.To4() != nil {
				return ipnet.IP.String()
			}
		}
	}
	return "127.0.0.1"
}

func clientID() string {
	// firmware default is pico-<board id> (mqtt.c)
	b := make([]byte, 8)
	rand.Read(b)
	return fmt.Sprintf("pico-%x", b)
}

func main() {
	broker := flag.String("broker", "tcp://localhost:1883", "MQTT broker address")
	name := flag.String("name", "frontdoor", "resource name (MQTT topic prefix)")
	hostname := flag.String("hostname", "", "reported hostname (defaults to name)")
	door := flag.String("door", "", "door name in access events (defaults to name)")
	ip := flag.String("ip", "", "reported doorip (defaults to a local interface address)")
	heartbeat := flag.Int("heartbeat", 60, "heartbeat interval in seconds")
	debug := flag.Bool("debug", false, "log published payloads")
	flag.Parse()

	if *hostname == "" {
		*hostname = *name
	}
	if *door == "" {
		*door = *name
	}
	if *ip == "" {
		*ip = localIP()
	}
	if *debug {
		log.SetLevel(log.DebugLevel)
	}

	cfg := defaultConfig()
	cfg.MQTTBroker = *broker
	cfg.MQTTTopicPrefix = *name
	cfg.Hostname = *hostname
	cfg.DoorName = *door
	cfg.HeartbeatInterval = *heartbeat

	d := &device{
		cfg:      cfg,
		acl:      &accessList{},
		bootTime: time.Now(),
		ip:       *ip,
	}

	opts := mqtt.NewClientOptions().
		AddBroker(*broker).
		SetClientID(clientID()).
		SetAutoReconnect(true).
		SetOnConnectHandler(d.onConnect)

	d.client = mqtt.NewClient(opts)
	log.Infof("[mqtt] Connecting to %s as %s (doorip %s)...", *broker, *name, *ip)
	if token := d.client.Connect(); token.Wait() && token.Error() != nil {
		log.Fatalf("connect failed: %s", token.Error())
	}

	go d.runHeartbeat()

	// simulate badge swipes: type a uid and press enter
	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			uid := strings.TrimSpace(scanner.Text())
			if uid == "" {
				continue
			}
			d.swipe(uid)
		}
	}()

	log.Info("type an rfid uid and press enter to simulate a badge swipe")
	select {}
}
