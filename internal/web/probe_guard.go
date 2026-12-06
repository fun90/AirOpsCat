package web

import (
	"container/list"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/fun90/airopscat/internal/store"
)

// 仅计入本应用没有提供、常被用来探测凭据或第三方后台的入口。
func sensitiveProbe(urlPath string) bool {
	return store.DefaultSensitiveProbeMatcher().Match(urlPath)
}

func scanClient(r *http.Request) netip.Addr {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	addr, _ := netip.ParseAddr(peer)
	addr = addr.Unmap()
	if addr.IsLoopback() { // 本机 Nginx 追加的最后一个地址，不接受外部请求自报的前缀。
		forwarded := r.Header.Get("X-Forwarded-For")
		if i := strings.LastIndexByte(forwarded, ','); i >= 0 {
			forwarded = forwarded[i+1:]
		}
		addr, _ = netip.ParseAddr(strings.TrimSpace(forwarded))
		addr = addr.Unmap()
	}
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return netip.Addr{}
	}
	return addr
}

type probeSource struct {
	ip    netip.Addr
	hits  int
	until time.Time
}

// probeGuard 的两张表分别限制待判定来源和已封禁来源的内存占用。
func probeGuard(next http.Handler, now func() time.Time, match func(string) bool, banDuration func() time.Duration, onBan func(netip.Addr)) http.Handler {
	if match == nil {
		match = sensitiveProbe
	}
	if banDuration == nil {
		banDuration = func() time.Duration { return time.Duration(store.DefaultSecurityBanHours) * time.Hour }
	}
	type bucket struct {
		entries map[netip.Addr]*list.Element
		order   list.List
	}
	pending := bucket{entries: make(map[netip.Addr]*list.Element)}
	banned := bucket{entries: make(map[netip.Addr]*list.Element)}
	remove := func(b *bucket, e *list.Element) { delete(b.entries, e.Value.(*probeSource).ip); b.order.Remove(e) }
	insert := func(b *bucket, s *probeSource) {
		if b.order.Len() >= 32768 {
			remove(b, b.order.Front())
		}
		b.entries[s.ip] = b.order.PushBack(s)
	}
	var mu sync.Mutex
	blocked := func(ip netip.Addr, probe bool) (deny, newBan bool) {
		if !ip.IsValid() {
			return false, false
		}
		mu.Lock()
		defer mu.Unlock()
		t := now()
		if e := banned.entries[ip]; e != nil {
			if t.Before(e.Value.(*probeSource).until) {
				return true, false
			}
			remove(&banned, e)
		}
		if !probe {
			return false, false
		}
		e := pending.entries[ip]
		if e != nil && !t.Before(e.Value.(*probeSource).until) {
			remove(&pending, e)
			e = nil
		}
		if e == nil {
			insert(&pending, &probeSource{ip: ip, hits: 1, until: t.Add(2 * time.Minute)})
			return false, false
		}
		s := e.Value.(*probeSource)
		s.hits++
		if s.hits < 3 {
			return false, false
		}
		remove(&pending, e)
		dur := banDuration()
		if dur <= 0 {
			dur = time.Duration(store.DefaultSecurityBanHours) * time.Hour
		}
		insert(&banned, &probeSource{ip: ip, until: t.Add(dur)})
		return true, true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := scanClient(r)
		if deny, newBan := blocked(ip, match(r.URL.Path)); deny {
			if newBan && onBan != nil {
				onBan(ip)
			}
			http.Error(w, "访问受限", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
