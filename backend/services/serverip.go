package services

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"betelite-go/config"
	"betelite-go/db"
)

// Flutterwave only accepts transfers from whitelisted IP addresses, but
// Render sends our traffic from a shared pool of 512 addresses and the one we
// get can change, most likely with each update. So the server looks up its own
// public address (as Flutterwave sees it) at every start and on every
// transfer, records which addresses worked or were refused, and tells the
// owner which address to add.

var ipClient = &http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}

var ipCache struct {
	sync.Mutex
	ip string
	at time.Time
}

// PublicIP returns the address this server's outgoing requests come from.
// fresh skips the 5-minute cache.
func PublicIP(ctx context.Context, fresh bool) string {
	ipCache.Lock()
	if !fresh && ipCache.ip != "" && time.Since(ipCache.at) < 5*time.Minute {
		ip := ipCache.ip
		ipCache.Unlock()
		return ip
	}
	ipCache.Unlock()
	client, urls := ipClient, []string{"https://api.ipify.org", "https://checkip.amazonaws.com", "https://ifconfig.me/ip"}
	if c := proxyClient(8 * time.Second); c != nil {
		// Flutterwave sees the relay's fixed address (the relay only allows ipify besides Flutterwave).
		client, urls = c, []string{"https://api.ipify.org"}
	}
	for _, u := range urls {
		req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
		req.Header.Set("User-Agent", "CrestArena/1.0")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
		resp.Body.Close()
		ip := strings.TrimSpace(string(b))
		if net.ParseIP(ip) != nil {
			ipCache.Lock()
			ipCache.ip, ipCache.at = ip, time.Now()
			ipCache.Unlock()
			return ip
		}
	}
	return ""
}

// ServerIP is one address the server has used.
type ServerIP struct {
	IP        string    `json:"ip"`
	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
	Versions  []string  `json:"versions"` // updates (deploys) that used it
	OK        int       `json:"ok"`       // transfers Flutterwave accepted from it
	Refused   int       `json:"refused"`  // transfers refused from it (403)
	Added     bool      `json:"added"`    // owner says it's on the Flutterwave whitelist
	Current   bool      `json:"current"`
}

func (s ServerIP) Known() bool { return s.OK > 0 || s.Added }

func recordIP(ctx context.Context, ip, event string) {
	if db.Pool == nil || ip == "" {
		return
	}
	ok, refused := 0, 0
	switch event {
	case "ok":
		ok = 1
	case "refused":
		refused = 1
	}
	db.Pool.Exec(ctx, `INSERT INTO server_ips (ip, versions, ok, refused) VALUES ($1, ARRAY[$2]::text[], $3, $4)
		ON CONFLICT (ip) DO UPDATE SET last_seen = NOW(), ok = server_ips.ok + $3, refused = server_ips.refused + $4,
		  versions = CASE WHEN $2 = ANY(server_ips.versions) THEN server_ips.versions ELSE (server_ips.versions || $2)[GREATEST(1, array_length(server_ips.versions, 1) - 18):] END`,
		ip, config.Cfg.AppVersion, ok, refused)
	db.Pool.Exec(ctx, "INSERT INTO server_ip_events (ip, version, event) VALUES ($1, $2, $3)", ip, config.Cfg.AppVersion, event)
	db.Pool.Exec(ctx, "DELETE FROM server_ip_events WHERE at < NOW() - INTERVAL '60 days'")
}

func getServerIP(ctx context.Context, ip string) *ServerIP {
	var s ServerIP
	if db.Pool.QueryRow(ctx, "SELECT ip, first_seen, last_seen, versions, ok, refused, added FROM server_ips WHERE ip = $1", ip).
		Scan(&s.IP, &s.FirstSeen, &s.LastSeen, &s.Versions, &s.OK, &s.Refused, &s.Added) != nil {
		return nil
	}
	return &s
}

// CheckServerIPOnStart runs once after each start (each update): records the
// address and alerts the owner and withdrawal admins if it's new.
func CheckServerIPOnStart() {
	if db.Pool == nil || !FlutterwaveReady() {
		return
	}
	time.Sleep(15 * time.Second) // let the server settle
	ctx := context.Background()
	ip := PublicIP(ctx, true)
	if ip == "" {
		log.Println("[SERVER-IP] couldn't look up the public address")
		return
	}
	recordIP(ctx, ip, "start")
	log.Printf("[SERVER-IP] this update (%s) sends from %s", config.Cfg.AppVersion, ip)
	if s := getServerIP(ctx, ip); s != nil && !s.Known() {
		alertNewIP(ctx, ip)
	}
}

func alertNewIP(ctx context.Context, ip string) {
	title := "Add " + ip + " to Flutterwave"
	msg := "After this update the server sends from " + ip + ". Add it in Flutterwave → Settings → IP Whitelisting before anyone withdraws, then tap \"I've added it\" in Admin → Withdrawals."
	alertPayoutAdmins(ctx, title, msg)
}

// alertPayoutAdmins tells the owner and every admin who handles withdrawals.
func alertPayoutAdmins(ctx context.Context, title, msg string, link ...string) {
	to := AdminLink("withdrawals", "", "")
	if len(link) > 0 && link[0] != "" {
		to = link[0]
	}
	NotifyAdminsAt(ctx, PermWithdrawals, title, msg, to)
	if config.Cfg.AdminEmail != "" {
		var owner string
		db.Pool.QueryRow(ctx, `SELECT id FROM users WHERE LOWER(email) = LOWER($1) AND NOT EXISTS (SELECT 1 FROM admin_roles r WHERE r.user_id = users.id AND $2 = ANY(r.perms))`,
			config.Cfg.AdminEmail, PermWithdrawals).Scan(&owner)
		if owner != "" {
			Notify(owner, "admin_review", title, msg, to, nil)
		}
	}
}

// noteTransfer records the result of a Flutterwave transfer from this server.
func noteTransfer(ctx context.Context, refused bool) string {
	ip := PublicIP(ctx, refused) // look again on a refusal: it may have changed
	if refused {
		recordIP(ctx, ip, "refused")
	} else {
		recordIP(ctx, ip, "ok")
	}
	return ip
}

// ServerIPs lists the addresses seen, newest first, and marks the current one.
func ServerIPs(ctx context.Context) (current string, list []ServerIP, err error) {
	current = PublicIP(ctx, false)
	if current != "" {
		recordIP(ctx, current, "check")
	}
	rows, err := db.Pool.Query(ctx, "SELECT ip, first_seen, last_seen, versions, ok, refused, added FROM server_ips ORDER BY last_seen DESC LIMIT 100")
	if err != nil {
		return current, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s ServerIP
		if rows.Scan(&s.IP, &s.FirstSeen, &s.LastSeen, &s.Versions, &s.OK, &s.Refused, &s.Added) == nil {
			s.Current = s.IP == current
			list = append(list, s)
		}
	}
	return current, list, nil
}

// MarkServerIPAdded records that the owner added (or removed) an address on the whitelist.
func MarkServerIPAdded(ctx context.Context, ip string, added bool) error {
	if net.ParseIP(ip) == nil {
		return userErr(400, "Not an IP address")
	}
	_, err := db.Pool.Exec(ctx, `INSERT INTO server_ips (ip, versions, added) VALUES ($1, '{}', $2)
		ON CONFLICT (ip) DO UPDATE SET added = $2`, ip, added)
	return err
}
