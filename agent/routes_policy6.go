package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"homelab-agent/internal/httpx"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	gw "homelab-agent/internal/gateway"
	"homelab-agent/internal/sysx"
)

const (
	policy6MaxDevices = 64
	policy6MaxZones   = 64
	zbfTableName      = "homelab_zbf"
	zbfBridgeTable    = "homelab_zbf_l2"
)

var (
	validZones   = map[string]bool{"internal": true, "iot": true, "vpn": true, "external": true, "gateway": true}
	validZbfActs = map[string]bool{"allow": true, "limit": true, "block": true}
)

type DevicePolicyRecord struct {
	PolicyVersion   int      `json:"policyVersion,omitempty"`
	MAC             string   `json:"mac"`
	Name            string   `json:"name"`
	IP              string   `json:"ip,omitempty"`
	DownMbps        int      `json:"downMbps"`
	UpMbps          int      `json:"upMbps"`
	ScheduleEnabled bool     `json:"scheduleEnabled"`
	WeekdayStart    string   `json:"weekdayStart"`
	WeekdayEnd      string   `json:"weekdayEnd"`
	WeekendStart    string   `json:"weekendStart"`
	WeekendEnd      string   `json:"weekendEnd"`
	WeeklyMask      []uint32 `json:"weeklyMask,omitempty"`
	DailyQuotaGB    float64  `json:"dailyQuotaGb"`
	QuotaAction     string   `json:"quotaAction"` // "throttle_1m" | "block"
	OverrideUntil   int64    `json:"overrideUntil,omitempty"`
	AppBlocks       []string `json:"appBlocks,omitempty"`
	Enabled         bool     `json:"enabled"`
	UpdatedAt       int64    `json:"updatedAt"`
}

type DeviceControlStore struct {
	// Fallback rescue journal on the data disk. Never considered by planDevices.
	ReleaseOwners *map[string]DevicePolicyRecord `json:"releaseOwners,omitempty"`
	AntiRandomMAC bool                           `json:"antiRandomMac"`
	Devices       map[string]DevicePolicyRecord  `json:"devices"`
}

type ZoneFirewallRule struct {
	ID             string `json:"id"`
	SrcZone        string `json:"srcZone"`
	DstZone        string `json:"dstZone"`
	Name           string `json:"name"`
	Action         string `json:"action"` // "allow" | "limit" | "block"
	ProtoPort      string `json:"protoPort"`
	Enabled        bool   `json:"enabled"`
	Builtin        bool   `json:"builtin,omitempty"`
	KernelEnforced bool   `json:"kernelEnforced"`
	Hits           int64  `json:"hits,omitempty"`
}

type ZoneFirewallStore struct {
	Rules []ZoneFirewallRule `json:"rules"`
}

type policy6State struct {
	a                *Agent
	mu               sync.Mutex
	applyMu          sync.Mutex // zone updates only
	devPath          string
	zonePath         string
	devStore         DeviceControlStore
	zoneStore        ZoneFirewallStore
	wolLast          map[string]time.Time
	lastIoTKey       string
	activeCount      atomic.Int32
	kernelUnknown    atomic.Bool
	releasePending   atomic.Bool
	releasePath      string
	releaseOwners    map[string]DevicePolicyRecord // pre-rescue identity, never used for enforcement
	deviceReadFailed bool
	deviceGate       ctlGate
	command          deviceCommand
	applied          devicePlan               // accessed only under deviceGate
	runtime          map[string]deviceRuntime // published under mu
	deviceError      string
	checkedAt        int64
	retryDevice      bool

	sendWOL  func(mac net.HardwareAddr) error
	applyZBF func(ctx context.Context, rules []ZoneFirewallRule, iotMACs []string) (bool, string, map[string]bool)
}

func defaultZoneRules() []ZoneFirewallRule {
	lanTarget := "LAN"
	if subnet := activeSite().LANSubnet; subnet != "" {
		lanTarget = subnet
	}
	return []ZoneFirewallRule{
		{ID: "zbf-iot-int-est", SrcZone: "iot", DstZone: "internal", Name: "允许已建立连接回包 (Established / Related)", Action: "allow", ProtoPort: "ALL / CT STATE", Enabled: true, Builtin: true},
		{ID: "zbf-iot-int-ha", SrcZone: "iot", DstZone: "internal", Name: "允许传感器与猫眼推送至 Home Assistant", Action: "allow", ProtoPort: "TCP 8123 / UDP 5353", Enabled: true, Builtin: true},
		{ID: "zbf-iot-int-drop", SrcZone: "iot", DstZone: "internal", Name: "拦截 IoT 经主路由向内网发起 TCP 主动扫描", Action: "block", ProtoPort: "TCP SYN -> " + lanTarget, Enabled: true, Builtin: true},
		{ID: "zbf-iot-vpn-drop", SrcZone: "iot", DstZone: "vpn", Name: "禁止 IoT 设备访问 Tailscale VPN 子网", Action: "block", ProtoPort: "ALL -> 100.64.0.0/10", Enabled: true, Builtin: true},
		{ID: "zbf-iot-ext-lim", SrcZone: "iot", DstZone: "external", Name: "限制 IoT 直连外网仅走 443 / 8883 端口（可选）", Action: "limit", ProtoPort: "TCP 443 / 8883 (非代理流)", Enabled: false, Builtin: true},
		{ID: "zbf-iot-gw-lim", SrcZone: "iot", DstZone: "gateway", Name: "禁止 IoT 访问主路由管理端口 (SSH / Web / API)", Action: "limit", ProtoPort: "TCP 22/80/443/4180/9090", Enabled: true, Builtin: true},
		{ID: "zbf-vpn-int-ok", SrcZone: "vpn", DstZone: "internal", Name: "允许 Tailscale 回家访问内网设备", Action: "allow", ProtoPort: "ALL", Enabled: true, Builtin: true},
		{ID: "zbf-ext-gw-drop", SrcZone: "external", DstZone: "gateway", Name: "严格拦截公网直接入站管理口", Action: "block", ProtoPort: "ALL INBOUND", Enabled: true, Builtin: true},
	}
}

func newPolicy6State(a *Agent) *policy6State {
	dir := ""
	if a != nil {
		dir = a.life.cfg.DataDir
	}
	s := &policy6State{
		a:        a,
		devPath:  dataFile(dir, "device-control.json"),
		zonePath: dataFile(dir, "zone-firewall.json"),
		devStore: DeviceControlStore{
			AntiRandomMAC: false,
			Devices:       map[string]DevicePolicyRecord{},
		},
		zoneStore: ZoneFirewallStore{
			Rules: defaultZoneRules(),
		},
		wolLast:  map[string]time.Time{},
		sendWOL:  sendMagicPacketUDP,
		applyZBF: applyZoneFirewallNFT,
	}
	if installedRouter && dir == routerDataDir {
		s.command = runDeviceCommand
	}
	if s.devPath != "" {
		raw, err := os.ReadFile(s.devPath)
		s.deviceReadFailed = err != nil && !os.IsNotExist(err) || installedRouter && !routerVolumeReady(dir)
		if err == nil {
			s.deviceReadFailed = true
			var loaded DeviceControlStore
			if len(raw) < 1<<20 && json.Unmarshal(raw, &loaded) == nil {
				s.deviceReadFailed = false
				if loaded.Devices == nil {
					loaded.Devices = map[string]DevicePolicyRecord{}
				}
				s.devStore = loaded
			}
		}
	}
	if s.zonePath != "" {
		if raw, err := os.ReadFile(s.zonePath); err == nil && len(raw) < 1<<20 {
			var loaded ZoneFirewallStore
			if json.Unmarshal(raw, &loaded) == nil && len(loaded.Rules) > 0 {
				s.zoneStore = loaded
			}
		}
	}
	s.initRescue()
	return s
}

func (s *policy6State) dataDir() string {
	if s.a != nil {
		return s.a.life.cfg.DataDir
	}
	return ""
}

func (s *policy6State) saveDevicesLocked() error {
	if s.deviceReadFailed || installedRouter && !routerVolumeReady(s.dataDir()) {
		return fmt.Errorf("设备策略存储未就绪")
	}
	if s.devPath == "" {
		return nil
	}
	raw, err := json.Marshal(s.devStore)
	if err != nil {
		return err
	}
	if err := sysx.Replace(s.devPath, raw, 0o600, true); err != nil {
		return err
	}
	if s.a != nil {
		(dbBridge{s.a}).syncPolicy6ToDB(s.devStore, s.zoneStore)
	}
	return nil
}

func (s *policy6State) saveZonesLocked() error {
	if s.zonePath == "" {
		return nil
	}
	raw, err := json.Marshal(s.zoneStore)
	if err != nil {
		return err
	}
	if err := atomicWriteFile(s.zonePath, raw, 0o644); err != nil {
		return err
	}
	if s.a != nil {
		(dbBridge{s.a}).syncPolicy6ToDB(s.devStore, s.zoneStore)
	}
	return nil
}

func (s *policy6State) lookupIPv4(mac string) string {
	if s.a == nil {
		return ""
	}
	mac = upperMAC(mac)
	if mac == "" {
		return ""
	}
	s.a.clients.mu.Lock()
	ip := s.a.clients.macToIPv4[mac]
	if ip == "" {
		ip = s.a.clients.macToIPv4[strings.ToLower(mac)]
	}
	s.a.clients.mu.Unlock()
	if parsed := net.ParseIP(strings.TrimSpace(ip)); parsed != nil {
		if v4 := parsed.To4(); v4 != nil {
			return v4.String()
		}
	}
	return ""
}

func randomShortID(prefix string) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}

type policyRoutesDeps interface {
	Policy6() *policy6State
	Control() *controlPlane
	RecordAudit(kind, level, summary string, fields map[string]string)
	HandleSQMMode(w http.ResponseWriter, r *http.Request)
	DiagnoseConnectivity(ctx context.Context, mac, ip, domain string) gw.DiagReport
	UPnPStatus(ctx context.Context) gw.UPnPStatus
}

type agentPolicyDeps struct{ a *Agent }

func (d agentPolicyDeps) Policy6() *policy6State { return d.a.sub.policy6 }

func (d agentPolicyDeps) Control() *controlPlane { return d.a.sub.ctl }

func (d agentPolicyDeps) RecordAudit(kind, level, summary string, fields map[string]string) {
	d.a.recordAudit(kind, level, summary, fields)
}

func (d agentPolicyDeps) HandleSQMMode(w http.ResponseWriter, r *http.Request) {
	opsBridge(d).handleSQMMode(w, r)
}

func (d agentPolicyDeps) DiagnoseConnectivity(ctx context.Context, mac, ip, domain string) gw.DiagReport {
	return gatewayBridge(d).diagnoseConnectivity(ctx, mac, ip, domain)
}

func (d agentPolicyDeps) UPnPStatus(ctx context.Context) gw.UPnPStatus {
	return gatewayBridge(d).upnpStatus(ctx)
}

type policy6Routes struct{ deps policyRoutesDeps }

func (h policy6Routes) register(mux *http.ServeMux) {
	// 1. Real Wake-on-LAN magic packet endpoint (with 1 req/s per-MAC rate limit)
	mux.HandleFunc("/api/v1/clients/wol", h.handleClientsWOL)
	// 2. Per-device QoS, schedule, daily quota & +30m temporary override
	mux.HandleFunc("/api/v1/policy/device-control", h.handleDevicePolicy)
	// 3. L2/L3 Zone-Based Firewall Matrix API
	mux.HandleFunc("/api/v1/policy/zones", h.handlePolicyZones)
}

func (h policy6Routes) handleClientsWOL(w http.ResponseWriter, r *http.Request) {
	p6 := h.deps.Policy6()
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		MAC  string `json:"mac"`
		Name string `json:"name"`
	}
	if err := decodeJSONBody(w, r, &req, 4096); err != nil {
		writeDecodeJSONError(w, err, "无效请求体")
		return
	}
	hw, err := net.ParseMAC(strings.TrimSpace(req.MAC))
	if err != nil || len(hw) != 6 || hw[0]&0x01 != 0 || hw.String() == "00:00:00:00:00:00" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效的单播 MAC 地址")
		return
	}
	macUpper := strings.ToUpper(hw.String())
	if p6 != nil {
		p6.mu.Lock()
		if last, ok := p6.wolLast[macUpper]; ok && time.Since(last) < time.Second {
			p6.mu.Unlock()
			writeAPIError(w, http.StatusTooManyRequests, httpx.CodeRateLimited, "操作过于频繁，请 1 秒后再试")
			return
		}
		p6.wolLast[macUpper] = time.Now()
		p6.mu.Unlock()
	}
	sender := sendMagicPacketUDP
	if p6 != nil && p6.sendWOL != nil {
		sender = p6.sendWOL
	}
	if err := sender(hw); err != nil {
		log.Printf("wol: send magic packet to %s failed: %v", macUpper, err)
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "发送魔术包失败")
		return
	}
	h.deps.RecordAudit("operation", "notice", "发送远程开机魔术包", map[string]string{
		"mac":    macUpper,
		"name":   strings.TrimSpace(req.Name),
		"status": "ok",
	})
	writeJSON(w, map[string]any{
		"ok":      true,
		"mac":     macUpper,
		"message": "已向 " + macUpper + " 发送局域网 Wake-on-LAN 魔术包",
	})
}

type policyZoneMutation struct {
	Action  string           `json:"action"` // "toggle" | "add" | "delete"
	ID      string           `json:"id"`
	Enabled bool             `json:"enabled"`
	Rule    ZoneFirewallRule `json:"rule"`
}

func (s *policy6State) applyZoneMutationLocked(req policyZoneMutation) (int, string) {
	switch req.Action {
	case "toggle":
		for i := range s.zoneStore.Rules {
			if s.zoneStore.Rules[i].ID == req.ID {
				s.zoneStore.Rules[i].Enabled = req.Enabled
				return 0, ""
			}
		}
		return http.StatusNotFound, "未找到该规则"
	case "add":
		nr := req.Rule
		nr.SrcZone = strings.ToLower(strings.TrimSpace(nr.SrcZone))
		nr.DstZone = strings.ToLower(strings.TrimSpace(nr.DstZone))
		nr.Action = strings.ToLower(strings.TrimSpace(nr.Action))
		nr.Name = strings.TrimSpace(nr.Name)
		nr.ProtoPort = strings.TrimSpace(nr.ProtoPort)
		if !validZones[nr.SrcZone] || !validZones[nr.DstZone] || !validZbfActs[nr.Action] || nr.Name == "" {
			return http.StatusBadRequest, "无效的区域或规则参数"
		}
		if len(s.zoneStore.Rules) >= policy6MaxZones {
			return http.StatusConflict, "区域规则数量已达上限 (64)"
		}
		if nr.ProtoPort == "" {
			nr.ProtoPort = "ALL"
		}
		nr.ID = randomShortID("zbf")
		nr.Enabled = true
		nr.Builtin = false
		s.zoneStore.Rules = append(s.zoneStore.Rules, nr)
		return 0, ""
	case "delete":
		for i := range s.zoneStore.Rules {
			if s.zoneStore.Rules[i].ID == req.ID {
				if s.zoneStore.Rules[i].Builtin {
					return http.StatusForbidden, "内置基础规则不可删除，可关闭开关停用"
				}
				s.zoneStore.Rules = append(s.zoneStore.Rules[:i], s.zoneStore.Rules[i+1:]...)
				return 0, ""
			}
		}
		return http.StatusNotFound, "未找到该规则"
	default:
		return http.StatusBadRequest, "未知操作"
	}
}

func (h policy6Routes) handlePolicyZones(w http.ResponseWriter, r *http.Request) {
	if isFNOSPlatform(activeSite()) {
		writeUnsupportedPlatform(w, "当前主机平台不支持网关安全域防火墙")
		return
	}
	p6 := h.deps.Policy6()
	if p6 == nil {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "策略服务未初始化")
		return
	}
	switch r.Method {
	case http.MethodGet:
		p6.mu.Lock()
		rules := append([]ZoneFirewallRule{}, p6.zoneStore.Rules...)
		p6.mu.Unlock()
		writeJSON(w, map[string]any{
			"rules":    rules,
			"iotCount": len(p6.collectIoTMACs()),
		})
	case http.MethodPost:
		var req policyZoneMutation
		if err := decodeJSONBody(w, r, &req, 8192); err != nil {
			writeDecodeJSONError(w, err, "无效请求体")
			return
		}
		p6.mu.Lock()
		if code, msg := p6.applyZoneMutationLocked(req); code != 0 {
			p6.mu.Unlock()
			writeAPIError(w, code, apiErrorCodeForStatus(code), msg)
			return
		}
		err := p6.saveZonesLocked()
		p6.mu.Unlock()
		if err != nil {
			log.Printf("policy6: save zones failed: %v", err)
			writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存失败")
			return
		}
		applied, msg, updatedRules := p6.reconcileZBF(context.WithoutCancel(r.Context()))
		h.deps.RecordAudit("operation", "notice", "变更安全域防火墙规则", map[string]string{
			"action":     req.Action,
			"id":         req.ID,
			"nftApplied": fmt.Sprintf("%v", applied),
		})
		writeJSON(w, map[string]any{
			"ok":         true,
			"rules":      updatedRules,
			"nftApplied": applied,
			"nftMessage": msg,
		})
	default:
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
	}
}
