# ResourceDummy
Resource Dummy is intended to be a fake implementation of a resource (for testing purposes).  i.e. a device that is capable of receiving updates from the membership server -- typically this will be a rfid reader.

It mirrors the MQTT contract of the hack-rfid pico firmware (see `src/event.c` there):

- subscribes to `<name>/cmd`
- publishes boot messages, access events, and command responses to `<name>/send`
- publishes heartbeats to `<name>/sync`

Supported commands (JSON on `<name>/cmd`, with optional `doorip` targeting):
`getuserlist`, `listuids`, `opendoor`, `deletuid`/`removeuser`, `deletusers`,
`adduser`, `addusers`, `getconf`, `updateconf`, `aclhash`

Like the firmware, UIDs are stored uppercase and deduplicated, and `aclhash`
is djb2 over the sorted UIDs rendered as 8 hex chars.

## run resourceDummy
```
go run resourcedummy.go -broker tcp://localhost:1883 -name frontdoor
```

Flags:

| flag | default | |
|---|---|---|
| `-broker` | `tcp://localhost:1883` | MQTT broker address |
| `-name` | `frontdoor` | resource name / topic prefix |
| `-hostname` | name | reported hostname |
| `-door` | name | door name in access events |
| `-ip` | local interface address | reported `doorip` (must match the resource address registered in the dashboard for targeted commands) |
| `-heartbeat` | `60` | heartbeat interval in seconds |
| `-debug` | off | log published payloads |

Type an rfid uid and press enter to simulate a badge swipe (publishes a
`Granted`/`Denied` access event depending on whether the uid is in the ACL).

## MQTT CLI
For MQTT cli, I'm using [hivemq](https://hivemq.github.io/mqtt-cli/docs/quick_start.html)

[hivemq cli installation](https://www.hivemq.com/blog/mqtt-cli/)

After installing hivemq, you should be able to run the shell scripts in this dir to simulate pub/sub to and from a resource.

## Authenticating

https://www.hivemq.com/blog/mqtt-security-fundamentals-authentication-username-password/
