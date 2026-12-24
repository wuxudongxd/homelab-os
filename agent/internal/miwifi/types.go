package miwifi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Sentinel errors returned by Client and ControlBackend operations.
var (
	ErrUnconfigured     = errors.New("miwifi: password not configured")
	ErrUnauthorized     = errors.New("miwifi: session token expired or invalid")
	ErrAuthFailed       = errors.New("miwifi: router authentication failed")
	ErrAuthLatched      = errors.New("miwifi: authentication halted after prior failure to prevent router lockout")
	ErrFamilyProtected  = errors.New("miwifi: device is managed by router parental protection")
	ErrImmuneDevice     = errors.New("miwifi: protected infrastructure or operator device cannot be paused")
	ErrInvalidMAC       = errors.New("miwifi: invalid MAC address")
	ErrReadbackMismatch = errors.New("miwifi: router state did not match requested WAN access change")
)

// RouterError represents a non-zero application code returned by a MiWiFi JSON endpoint.
// Path never contains the session token.
type RouterError struct {
	Path string
	Code int
	Msg  string
}

func (e *RouterError) Error() string {
	if e.Msg != "" {
		return fmt.Sprintf("miwifi %s: code %d (%s)", e.Path, e.Code, e.Msg)
	}
	return fmt.Sprintf("miwifi %s: code %d", e.Path, e.Code)
}

// Config configures the MiWiFi HTTP API client.
// Password is never serialized or formatted by String().
type Config struct {
	BaseURL        string        // e.g. "http://192.0.2.1"
	Username       string        // default "admin"
	Password       string        `json:"-"` // empty => degraded unconfigured mode
	ClientMAC      string        // optional lowercase MAC for nonce; empty => auto-detect
	RequestTimeout time.Duration // default 4s
	HTTPClient     *http.Client  // optional custom client for tests
}

// String redacts Password so Config is safe to format or log.
func (c Config) String() string {
	pwState := "unset"
	if c.Password != "" {
		pwState = "redacted"
	}
	return fmt.Sprintf("miwifi.Config{BaseURL:%q, Username:%q, Password:%s}", c.BaseURL, c.Username, pwState)
}

// AuthState describes router authentication state without exposing secrets.
type AuthState string

const (
	AuthUnconfigured AuthState = "unconfigured"
	AuthOK           AuthState = "ok"
	AuthFailed       AuthState = "auth_failed"
	AuthUnreachable  AuthState = "unreachable"
)

// HealthStatus summarizes router reachability and authentication health.
type HealthStatus struct {
	Configured  bool      `json:"configured"`
	Reachable   bool      `json:"reachable"`
	AuthState   AuthState `json:"authState"`
	LastError   string    `json:"lastError,omitempty"`
	LastOKAt    time.Time `json:"lastOkAt,omitempty"`
	RouterModel string    `json:"routerModel,omitempty"`
	Hardware    string    `json:"hardware,omitempty"`
	ROMVersion  string    `json:"romVersion,omitempty"`
	RouterName  string    `json:"routerName,omitempty"`
	RouterID    string    `json:"routerId,omitempty"`
}

// InitInfo holds unauthenticated metadata from /api/xqsystem/init_info.
type InitInfo struct {
	Hardware       string
	Model          string
	DisplayName    string
	RouterName     string
	ROMVersion     string
	RouterID       string
	MiIODID        string
	NewEncryptMode int // 1 => SHA-256, 0 => SHA-1
	Support160M    bool
	IPv6Supported  bool
	IsSupportMesh  bool
	ChildRouter    bool
}

// RouterStatus is the normalized output of /api/misystem/status.
type RouterStatus struct {
	SampledAt        time.Time
	CPUCore          int
	CPUHz            string
	CPULoadRatio     *float64 // 0.0..1.0; nil if invalid/negative
	MemUsageRatio    *float64 // 0.0..1.0
	MemTotalMB       int
	MemType          string
	MemHz            string
	TempC            *float64 // nil when router reports <= 0
	UptimeSec        int64
	OnlineCount      int
	TotalCount       int
	HardwareMAC      string
	Platform         string
	Version          string
	Channel          string
	DisplayName      string
	WANDownBytesSec  int64
	WANUpBytesSec    int64
	WANDownTotal     uint64
	WANUpTotal       uint64
	WANMaxDownBytesS int64
	WANMaxUpBytesS   int64
	DevOnlineSec     map[string]int64
}

// NewStatusSummary captures per-band station counts from /api/misystem/newstatus.
// Wi-Fi passphrases are never decoded or stored.
type NewStatusSummary struct {
	OnlineCount int
	BSD         bool
	SSID2G      string
	Clients2G   int
	SSID5G      string
	Clients5G   int
}

// RouterClient merges /api/misystem/devicelist?online=0 and /api/xqnetwork/macbind_info.
type RouterClient struct {
	MAC             string // uppercase AA:BB:CC:DD:EE:FF
	IP              string
	Name            string
	OriginName      string
	Online          bool
	FixedIP         bool
	ConnType        int    // 0=wired, 1=2.4G, 2=5G, 3=guest, 4=mesh, 5=5G-game
	Iface           string // "eth", "wl1", "wl0", ...
	Band            string // "wired" | "2.4g" | "5g" | "iot"
	IsAP            int    // 0=client, 4=mesh master, 8=mesh child
	ParentMAC       string
	WANAllowed      bool
	FamilyProtected bool
	UptimeSec       int64
	DownBytesSec    int64
	UpBytesSec      int64
	TotalDownBytes  uint64
	TotalUpBytes    uint64
	HasCumulative   bool
}

// DHCPBinding describes a static DHCP reservation from /api/xqnetwork/macbind_info.list.
type DHCPBinding struct {
	MAC  string
	IP   string
	Name string
}

// DHCPPoolInfo describes the LAN DHCP server range from /api/xqnetwork/lan_dhcp.
type DHCPPoolInfo struct {
	Enabled   bool
	LANIP     string
	LANMask   string
	StartHost int
	Limit     int
	StartIP   string
	EndIP     string
	LeaseTime string
}

// RouterPort merges /api/misystem/get_ps_map, /api/xqnetwork/lan_info, and /api/xqnetwork/wan_link.
type RouterPort struct {
	Index        int
	Label        string
	Role         string // "wan" | "lan"
	MaxSpeedMbps int    // physical port capability (e.g. 1000 or 2500)
	LinkUp       bool
}

// RouterWAN merges /api/xqnetwork/wan_info, /api/xqnetwork/wan_link, and /api/xqnetwork/pppoe_status.
type RouterWAN struct {
	LinkUp      bool
	Status      int
	Proto       string // "dhcp" | "pppoe" | "static"
	IPv4        string
	Netmask     string
	Gateway     string
	DNS         []string
	MTU         int
	UptimeSec   int64
	MAC         string
	IPv6Enabled bool
	IPv6Mode    string
	IPv6Prefix  string
}

// RouterRadio is normalized from /api/xqnetwork/wifi_detail_all.
// Wi-Fi password is never decoded or stored.
type RouterRadio struct {
	Iface         string // "wl1" (2.4G) | "wl0" (5G)
	SSID          string
	Band          string // "2.4 GHz" | "5 GHz"
	Enabled       bool
	Channel       int
	WidthMHz      int
	WiFiMode      string
	TxPowerMode   string // "max" | "mid" | "min"
	NoiseFloorDbm *int   // populated only when router reports < 0
	Hidden        bool
	IsGuest       bool
	ClientsCount  int
}

// PortForwardRule is normalized from /api/xqsystem/portforward?ftype=1|2.
type PortForwardRule struct {
	Name     string
	Proto    string // "TCP" | "UDP" | "TCP/UDP"
	SrcPort  string
	DestIP   string
	DestPort string
	IsRange  bool
}

// UPnPLeaseInfo is a single active UPnP mapping from /api/xqsystem/upnp.
type UPnPLeaseInfo struct {
	Proto   string
	ExtPort int
	IntAddr string
	IntPort int
	Desc    string
}

// UPnPInfo summarizes /api/xqsystem/upnp.
type UPnPInfo struct {
	Known   bool
	Enabled bool
	Leases  []UPnPLeaseInfo
}

// QoSDeviceLimit describes one per-device QoS rule from /api/misystem/qos_info.
type QoSDeviceLimit struct {
	MAC           string
	Name          string
	MaxUpKBps     float64
	MaxDownKBps   float64
	Level         int
}

// QoSInfo summarizes /api/misystem/qos_info.
type QoSInfo struct {
	Known          bool
	Enabled        bool
	Mode           int
	UploadBandMbps float64
	DownBandMbps   float64
	Devices        []QoSDeviceLimit
}

// TopoInfo summarizes /api/misystem/topo_graph and /api/misystem/router_name.
type TopoInfo struct {
	Name      string
	Locale    string
	Hardware  string
	IP        string
	SSID      string
	Mode      int
	MeshCount int
	Online    int
}

// Snapshot is an immutable view of the latest fused router state.
type Snapshot struct {
	Health       HealthStatus
	Init         *InitInfo
	Status       *RouterStatus
	NewStatus    *NewStatusSummary
	WAN          *RouterWAN
	LANIP        string
	LANMAC       string
	DHCPPool     *DHCPPoolInfo
	RouterName   string
	Locale       string
	Ports        []RouterPort
	Radios       []RouterRadio
	MLOSupport   bool
	MLOEnabled   bool
	Clients      []RouterClient
	DHCPBindings []DHCPBinding
	PortForwards []PortForwardRule
	DMZKnown     bool
	DMZEnabled   bool
	UPnP         UPnPInfo
	QoS          QoSInfo
	Topo         *TopoInfo
	UpdatedAt    time.Time
}

// Client defines the concurrency-safe MiWiFi router API contract.
type Client interface {
	Health() HealthStatus
	SetPassword(password string)
	ResetAuthFailure()

	FetchInitInfo(ctx context.Context) (*InitInfo, error)
	FetchStatus(ctx context.Context) (*RouterStatus, error)
	FetchNewStatus(ctx context.Context) (*NewStatusSummary, error)
	FetchClients(ctx context.Context) ([]RouterClient, []DHCPBinding, error)
	FetchWAN(ctx context.Context) (*RouterWAN, error)
	FetchPorts(ctx context.Context) ([]RouterPort, string, string, error)
	FetchRadios(ctx context.Context) ([]RouterRadio, bool, bool, error)
	FetchDHCPPool(ctx context.Context) (*DHCPPoolInfo, error)
	FetchPortForwards(ctx context.Context) ([]PortForwardRule, *bool, error)
	FetchUPnP(ctx context.Context) (UPnPInfo, error)
	FetchQoS(ctx context.Context) (QoSInfo, error)
	FetchTopo(ctx context.Context) (*TopoInfo, error)

	SetDeviceWANAccess(ctx context.Context, mac string, allow bool) error
}
