package reading

import (
	"slices"
	"strings"
)

// Controllers: the sources of the router and controller connectors, one each, named as the connector.
var Controllers = []string{"openwrt", "mikrotik", "unifi", "omada", "opnsense", "tr064", "netgear"}

// ControllerAP: the AP a controller connector's Wi-Fi client is on, as presence keeps it: «openwrt/phy1-ap0».
func ControllerAP(connector, ap string) string { return connector + "/" + ap }

// FromController: that AP is some controller connector's (and not the EWC's or the TP-Link's).
func FromController(ap string) bool {
	c, _, ok := strings.Cut(ap, "/")
	return ok && slices.Contains(Controllers, c)
}

// NetworkData is what a router or controller connector delivers (openwrt, mikrotik, unifi, omada, opnsense, tr064, netgear), the
// same for all of them (contract: NetworkData). nil is «not known», never 0.
type NetworkData struct {
	System       NetSystem      `json:"system"`
	Clients      []NetClient    `json:"clients"`
	Interfaces   []NetInterface `json:"interfaces"`
	APs          []NetAP        `json:"aps"`
	Switches     []NetSwitch    `json:"switches"`
	Gateways     []NetGateway   `json:"gateways,omitempty"` // only a controller that manages them (omada)
	WAN          *NetWAN        `json:"wan"`
	DroppedNoMac int            `json:"droppedNoMac"`
	Unknowns     []string       `json:"unknowns,omitempty"` // http_clear_text: read over plain http, its login and data unencrypted
}

// NetSystem: the device itself.
type NetSystem struct {
	Name    *string `json:"name"`
	Model   *string `json:"model"`
	Version *string `json:"version"`
	UptimeS *int64  `json:"uptimeS"`
}

// NetClient always has a MAC: presence never keys on an IP alone.
type NetClient struct {
	MAC       string  `json:"mac"`
	IP        *string `json:"ip"`
	Name      *string `json:"name"`
	Wired     *bool   `json:"wired"`
	AP        *string `json:"ap"`
	Port      *string `json:"port"`
	Band      *string `json:"band"`
	RSSI      *int    `json:"rssi"`
	LeaseOnly bool    `json:"leaseOnly"`
}

// NetInterface of the router.
type NetInterface struct {
	Name   string  `json:"name"`
	State  *string `json:"state"` // up | down | off
	Mbps   *int    `json:"mbps"`
	InBps  *int64  `json:"inBps"`
	OutBps *int64  `json:"outBps"`
	Errors *int64  `json:"errors"`
}

// NetAP managed by a controller.
type NetAP struct {
	MAC     string  `json:"mac"`
	Name    *string `json:"name"`
	Model   *string `json:"model"`
	Clients *int    `json:"clients"`
}

// NetSwitch managed by a controller.
type NetSwitch struct {
	MAC   string          `json:"mac"`
	Name  *string         `json:"name"`
	Model *string         `json:"model"`
	Ports []NetSwitchPort `json:"ports"`
}

// NetGateway managed by a controller (the router it adopted).
type NetGateway struct {
	MAC   string  `json:"mac"`
	Name  *string `json:"name"`
	Model *string `json:"model"`
}

// NetSwitchPort of a controller's switch.
type NetSwitchPort struct {
	Port  string  `json:"port"`
	State *string `json:"state"`
	Mbps  *int    `json:"mbps"`
	PoE   *bool   `json:"poe"`
}

// NetWAN: the internet side.
type NetWAN struct {
	State  *string `json:"state"`
	InBps  *int64  `json:"inBps"`
	OutBps *int64  `json:"outBps"`
}

// NewNetworkData with every list empty, not null.
func NewNetworkData() NetworkData {
	return NetworkData{Clients: []NetClient{}, Interfaces: []NetInterface{}, APs: []NetAP{}, Switches: []NetSwitch{}}
}
