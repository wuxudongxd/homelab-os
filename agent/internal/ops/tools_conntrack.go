package ops

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"homelab-agent/internal/httpx"
)

const (
	ConntrackMaxLines   = 400000
	ConntrackKeepFor    = 5 * time.Second
	ConntrackKeepBytes  = 8 << 20
	ConntrackCheckEvery = 512
)

type ConntrackRow struct {
	Family    string `json:"family"`
	Proto     string `json:"proto"`
	State     string `json:"state,omitempty"`
	TTL       int    `json:"ttl"`
	Src       string `json:"src"`
	Dst       string `json:"dst"`
	Sport     int    `json:"sport,omitempty"`
	Dport     int    `json:"dport,omitempty"`
	ReplySrc  string `json:"replySrc,omitempty"`
	ReplyDst  string `json:"replyDst,omitempty"`
	OutBytes  int64  `json:"outBytes"`
	InBytes   int64  `json:"inBytes"`
	Assured   bool   `json:"assured,omitempty"`
	Unreplied bool   `json:"unreplied,omitempty"`
	Mark      string `json:"mark,omitempty"`
	SrcName   string `json:"srcName,omitempty"`
}

func ParseConntrackRow(line string) (ConntrackRow, bool) {
	f := strings.Fields(line)
	if len(f) < 8 {
		return ConntrackRow{}, false
	}
	row := ConntrackRow{Family: f[0], Proto: f[2]}
	row.TTL, _ = strconv.Atoi(f[4])
	rest := f[5:]
	if len(rest) > 0 && !strings.Contains(rest[0], "=") && !strings.HasPrefix(rest[0], "[") {
		row.State = rest[0]
		rest = rest[1:]
	}
	dir := 0
	seenSrc := false
	for _, tok := range rest {
		switch tok {
		case "[ASSURED]":
			row.Assured = true
			continue
		case "[UNREPLIED]":
			row.Unreplied = true
			continue
		}
		k, v, ok := strings.Cut(tok, "=")
		if !ok {
			continue
		}
		if k == "src" {
			if seenSrc {
				dir = 1
			}
			seenSrc = true
		}
		switch {
		case k == "src" && dir == 0:
			row.Src = v
		case k == "dst" && dir == 0:
			row.Dst = v
		case k == "sport" && dir == 0:
			row.Sport, _ = strconv.Atoi(v)
		case k == "dport" && dir == 0:
			row.Dport, _ = strconv.Atoi(v)
		case k == "bytes" && dir == 0:
			row.OutBytes, _ = strconv.ParseInt(v, 10, 64)
		case k == "src" && dir == 1:
			row.ReplySrc = v
		case k == "dst" && dir == 1:
			row.ReplyDst = v
		case k == "bytes" && dir == 1:
			row.InBytes, _ = strconv.ParseInt(v, 10, 64)
		case k == "mark" && v != "0":
			row.Mark = v
		}
	}
	if row.Src == "" || row.Dst == "" {
		return ConntrackRow{}, false
	}
	for _, p := range []*string{&row.Src, &row.Dst, &row.ReplySrc, &row.ReplyDst} {
		if addr, err := netip.ParseAddr(*p); err == nil {
			*p = addr.String()
		}
	}
	if row.ReplySrc == row.Dst {
		row.ReplySrc = ""
	}
	if row.ReplyDst == row.Src {
		row.ReplyDst = ""
	}
	return row, true
}

type ConntrackSnapshot struct {
	Path           string
	At             time.Time
	Partial        bool
	Data           []byte
	Offsets, Samba []uint32
	filter         [3]string
	matches        []uint32
}

func (s *ConntrackSnapshot) Line(start uint32) []byte {
	b := s.Data[start:]
	return b[:bytes.IndexByte(b, '\n')]
}

func (s *ConntrackSnapshot) MatchesCache(path string) bool {
	return s != nil && s.Path == path && time.Since(s.At) < ConntrackKeepFor
}

func ScanConntrackWrapped[T any](ctx context.Context, cache *atomic.Pointer[ConntrackSnapshot], wrapped *atomic.Pointer[T], path string, fresh bool, wrap func(*ConntrackSnapshot) *T, unwrap func(*T) *ConntrackSnapshot) (*T, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cur := wrapped.Load(); !fresh && cur != nil && unwrap(cur).MatchesCache(path) {
		return cur, nil
	}
	snap, err := ScanConntrack(ctx, cache, path, fresh, func(exp *ConntrackSnapshot) {
		if cur := wrapped.Load(); cur != nil && unwrap(cur) == exp {
			wrapped.CompareAndSwap(cur, nil)
		}
	})
	if err != nil {
		return nil, err
	}
	if cur := wrapped.Load(); cur != nil && unwrap(cur) == snap {
		return cur, nil
	}
	w := wrap(snap)
	wrapped.Store(w)
	return w, nil
}

func ScanConntrack(ctx context.Context, cache *atomic.Pointer[ConntrackSnapshot], path string, fresh bool, onExpire func(*ConntrackSnapshot)) (*ConntrackSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s := cache.Load(); !fresh && s.MatchesCache(path) {
		return s, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 256<<10)
	s := &ConntrackSnapshot{Path: path}
	for sc.Scan() {
		if len(s.Offsets)%ConntrackCheckEvery == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		line := sc.Bytes()
		if len(s.Offsets) >= ConntrackMaxLines || len(s.Data)+len(line)+1 > ConntrackKeepBytes {
			s.Partial = true
			break
		}
		start := uint32(len(s.Data))
		s.Offsets = append(s.Offsets, start)
		s.Data = append(append(s.Data, line...), '\n')
		if (bytes.Contains(line, []byte(" dport=445 ")) || bytes.Contains(line, []byte(" dport=139 "))) && bytes.Contains(line, []byte(" tcp ")) {
			s.Samba = append(s.Samba, start)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	at := time.Now()
	s.At = at
	cache.Store(s)
	time.AfterFunc(ConntrackKeepFor, func() {
		if cur := cache.Load(); cur != nil && cur.At == at {
			if cache.CompareAndSwap(cur, nil) && onExpire != nil {
				onExpire(cur)
			}
		}
	})
	return s, nil
}

func (s *ConntrackSnapshot) SelectRows(ctx context.Context, needle, proto, state string) ([]uint32, error) {
	key := [3]string{needle, proto, state}
	if key == [3]string{} {
		return s.Offsets, nil
	}
	if key == s.filter {
		return s.matches, nil
	}
	needleB, protoB, stateB := []byte(needle), []byte(" "+proto+" "), []byte(" "+state+" ")
	ipv6 := strings.Contains(needle, ":")
	fold := strings.ContainsAny(needle, "abcdefghijklmnopqrstuvwxyz")
	var matches []uint32
	var lower []byte
	for i, start := range s.Offsets {
		if i%ConntrackCheckEvery == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		line := s.Line(start)
		if proto != "" && !bytes.Contains(line, protoB) || state != "" && !bytes.Contains(line, stateB) {
			continue
		}
		if ipv6 {
			if !bytes.Contains(line, []byte(":")) {
				continue
			}
			row, ok := ParseConntrackRow(string(line))
			if !ok || !strings.Contains(row.Src, needle) && !strings.Contains(row.Dst, needle) &&
				!strings.Contains(row.ReplySrc, needle) && !strings.Contains(row.ReplyDst, needle) {
				continue
			}
		} else if needle != "" && !bytes.Contains(line, needleB) {
			if !fold {
				continue
			}
			lower = append(lower[:0], line...)
			for j, b := range lower {
				if b >= 'A' && b <= 'Z' {
					lower[j] += 'a' - 'A'
				}
			}
			if !bytes.Contains(lower, needleB) {
				continue
			}
		}
		matches = append(matches, start)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.filter, s.matches = key, matches
	return matches, nil
}

type ConntrackDeps struct {
	Slot       chan struct{}
	Scan       func(ctx context.Context, fresh bool) (*ConntrackSnapshot, error)
	LocalAddrs func() map[string]bool
	LookupName func(ips []string) map[string]string
	Scope      string
}

func HandleConntrack(w http.ResponseWriter, r *http.Request, d ConntrackDeps) {
	if r.Method != http.MethodGet {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	needle := strings.ToLower(strings.TrimSpace(q.Get("q")))
	proto, state := strings.ToLower(q.Get("proto")), strings.ToUpper(q.Get("state"))
	page, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("size"))
	if size < 1 || size > 200 {
		size = 50
	}
	if page < 0 || page > 100000 || len(needle) > 64 || len(proto) > 8 || len(state) > 16 {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效筛选")
		return
	}
	if !TrySlot(d.Slot) {
		WriteBusy(w, "连接表正在读取")
		return
	}
	defer func() { <-d.Slot }()
	rows := make([]ConntrackRow, 0, size)
	table, err := d.Scan(r.Context(), q.Get("fresh") == "1")
	if err != nil {
		if r.Context().Err() == nil {
			httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "无法读取连接表")
		}
		return
	}
	index, err := table.SelectRows(r.Context(), needle, proto, state)
	if err != nil {
		return
	}
	start := min(page*size, len(index))
	ips := make([]string, 0, size)
	for _, offset := range index[start:min(start+size, len(index))] {
		if r.Context().Err() != nil {
			return
		}
		if row, ok := ParseConntrackRow(string(table.Line(offset))); ok {
			rows = append(rows, row)
			ips = append(ips, row.Src)
		}
	}
	if d.LookupName != nil {
		names := d.LookupName(ips)
		for i := range rows {
			rows[i].SrcName = names[rows[i].Src]
		}
	}
	out := map[string]any{"total": len(table.Offsets), "matched": len(index), "page": page, "size": size, "rows": rows}
	if d.Scope != "" {
		out["scope"] = d.Scope
	}
	if table.Partial {
		out["partial"] = true
	}
	httpx.WriteJSON(w, out)
}

func HandleSambaSessions(w http.ResponseWriter, r *http.Request, d ConntrackDeps) {
	if r.Method != http.MethodGet {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	if !TrySlot(d.Slot) {
		WriteBusy(w, "连接表正在读取")
		return
	}
	defer func() { <-d.Slot }()
	type session struct {
		IP       string `json:"ip"`
		Name     string `json:"name,omitempty"`
		Conns    int    `json:"conns"`
		InBytes  int64  `json:"inBytes"`
		OutBytes int64  `json:"outBytes"`
		IdleTTL  int    `json:"ttl"`
	}
	table, err := d.Scan(r.Context(), r.URL.Query().Get("fresh") == "1")
	if err != nil {
		if r.Context().Err() == nil {
			httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "无法读取连接表")
		}
		return
	}
	localFn := d.LocalAddrs
	if localFn == nil {
		localFn = LocalAddrs
	}
	local := localFn()
	byIP := map[string]*session{}
	partial := table.Partial
	for _, start := range table.Samba {
		if r.Context().Err() != nil {
			return
		}
		row, ok := ParseConntrackRow(string(table.Line(start)))
		if !ok || row.State != "ESTABLISHED" || row.Dport != 445 && row.Dport != 139 || len(local) > 0 && !local[row.Dst] {
			continue
		}
		s := byIP[row.Src]
		if s == nil {
			if len(byIP) >= 64 {
				partial = true
				continue
			}
			s = &session{IP: row.Src}
			byIP[row.Src] = s
		}
		s.Conns++
		s.InBytes += row.OutBytes
		s.OutBytes += row.InBytes
		s.IdleTTL = max(s.IdleTTL, row.TTL)
	}
	ips := make([]string, 0, len(byIP))
	for ip := range byIP {
		ips = append(ips, ip)
	}
	var names map[string]string
	if d.LookupName != nil {
		names = d.LookupName(ips)
	}
	out := make([]session, 0, len(byIP))
	for _, s := range byIP {
		if names != nil {
			s.Name = names[s.IP]
		}
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IP < out[j].IP })
	res := map[string]any{"sessions": out}
	if partial {
		res["partial"] = true
	}
	httpx.WriteJSON(w, res)
}

func LocalAddrs() map[string]bool {
	out := map[string]bool{}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if addr, ok := netip.AddrFromSlice(n.IP); ok {
				out[addr.Unmap().String()] = true
			}
		}
	}
	return out
}
