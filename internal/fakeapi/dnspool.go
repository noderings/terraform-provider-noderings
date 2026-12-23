package fakeapi

import (
	"net/http"
	"net/netip"
	"sort"
	"strings"
)

// DNS Failover pools. The fake follows the real API's rules the provider
// depends on: defaults, normalised addresses, the checks of a create or
// update, endpoints matched by ID on update, and what delete leaves behind.

type poolEndpoint struct {
	ID        string
	Address   string
	Label     string
	Priority  int
	MonitorID string
	Drained   bool
	Weight    int
	Region    string
	healthy   bool
}

type pool struct {
	ID, ZoneID, Name, Type string
	TTL                    int64
	Hold                   int
	Enabled, Locked        bool
	Forced                 string
	Channels               []string
	Mode, AllDown          string
	Fallback               string
	Endpoints              []*poolEndpoint
	published              []string
	reason                 string
}

type poolState struct {
	closed bool
	pools  map[string]*pool
}

func pools(s *Server) *poolState {
	return state(s, "dnspools", func() *poolState { return &poolState{pools: map[string]*pool{}} })
}

// SetDNSFailoverAvailable opens or closes DNS Failover for the organization,
// as the early access list does.
func (s *Server) SetDNSFailoverAvailable(open bool) {
	s.With(func() { pools(s).closed = !open })
}

// DeletePoolOutOfBand removes a pool as if someone deleted it in the console.
func (s *Server) DeletePoolOutOfBand(id string) {
	s.With(func() { delete(pools(s).pools, id) })
}

// SetPoolEndpointHealth marks an endpoint up or down, as its uptime monitor
// would, and publishes the pool's new answer.
func (s *Server) SetPoolEndpointHealth(poolID, address string, healthy bool) {
	s.With(func() {
		p := pools(s).pools[poolID]
		if p == nil {
			return
		}
		for _, e := range p.Endpoints {
			if e.Address == address {
				e.healthy = healthy
			}
		}
		p.publish()
	})
}

// PoolRecord returns the plain record a deleted pool left in its zone.
func (s *Server) PoolRecord(zoneID, name, rrtype string) []string {
	var out []string
	s.With(func() {
		if z := s.zones[zoneID]; z != nil {
			if rec := z.records[name+"|"+rrtype]; rec != nil {
				out = append([]string{}, rec.RData...)
			}
		}
	})
	return out
}

const poolsClosed = "DNS Failover is not available for this organization yet."

var poolContinents = map[string]bool{"AF": true, "AN": true, "AS": true, "EU": true, "NA": true, "OC": true, "SA": true}

type poolEndpointIn struct {
	ID        string `json:"id"`
	Address   string `json:"address"`
	Label     string `json:"label"`
	Priority  int    `json:"priority"`
	MonitorID string `json:"monitorId"`
	Drained   bool   `json:"drained"`
	Weight    int    `json:"weight"`
	Region    string `json:"region"`
}

type poolIn struct {
	ZoneID           string           `json:"zoneId"`
	Name             string           `json:"name"`
	Type             string           `json:"type"`
	TTL              flexInt          `json:"ttl"`
	HoldSeconds      int              `json:"holdSeconds"`
	Enabled          bool             `json:"enabled"`
	Locked           bool             `json:"locked"`
	ForcedEndpointID string           `json:"forcedEndpointId"`
	Endpoints        []poolEndpointIn `json:"endpoints"`
	ChannelIDs       []string         `json:"channelIds"`
	Mode             string           `json:"mode"`
	AllDown          string           `json:"allDown"`
	Fallback         string           `json:"fallback"`
}

func poolAddress(rrtype, raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if rrtype == "CNAME" {
		h := strings.TrimSuffix(strings.ToLower(raw), ".")
		if h == "" {
			return "", "A host name is required."
		}
		if _, err := netip.ParseAddr(h); err == nil {
			return "", h + " is an IP address. A CNAME pool needs host names; use an A or AAAA pool for addresses."
		}
		if !strings.Contains(h, ".") {
			return "", h + " is not a full host name."
		}
		return h, ""
	}
	a, err := netip.ParseAddr(raw)
	if err != nil {
		return "", "Endpoint address " + raw + " is not an IP address."
	}
	a = a.Unmap().WithZone("")
	if rrtype == "A" && !a.Is4() {
		return "", "An A pool needs IPv4 addresses. " + a.String() + " is IPv6."
	}
	if rrtype == "AAAA" && !a.Is6() {
		return "", "An AAAA pool needs IPv6 addresses. " + a.String() + " is IPv4."
	}
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return "", a.String() + " is not a public address."
	}
	return a.String(), ""
}

// settings checks everything a create and an update share and returns the
// values to store, or an error message.
func (in *poolIn) settings(rrtype string) (mode, allDown, fallback string, eps []*poolEndpoint, msg string) {
	mode, allDown = strings.ToLower(strings.TrimSpace(in.Mode)), strings.ToLower(strings.TrimSpace(in.AllDown))
	if mode == "" {
		mode = "failover"
	}
	if allDown == "" {
		allDown = "keep"
	}
	switch mode {
	case "failover":
	case "weighted", "geo":
		if rrtype == "CNAME" {
			return mode, allDown, "", nil, "A CNAME pool answers with one host name, so it can only fail over. Use an A or AAAA pool for weighted or geo answers."
		}
	default:
		return mode, allDown, "", nil, "Mode must be failover, weighted or geo."
	}
	switch allDown {
	case "keep", "all":
	case "fallback":
		var bad string
		if fallback, bad = poolAddress(rrtype, in.Fallback); bad != "" {
			return mode, allDown, "", nil, "The fallback is not valid. " + bad
		}
	default:
		return mode, allDown, "", nil, "The all-down setting must be keep, all or fallback."
	}
	if len(in.Endpoints) == 0 {
		return mode, allDown, fallback, nil, "Add at least one endpoint."
	}
	seen := map[string]bool{}
	for _, e := range in.Endpoints {
		addr, bad := poolAddress(rrtype, e.Address)
		if bad != "" {
			return mode, allDown, fallback, nil, bad
		}
		if seen[addr] {
			return mode, allDown, fallback, nil, "Address " + addr + " is listed twice."
		}
		seen[addr] = true
		x := &poolEndpoint{ID: strings.TrimSpace(e.ID), Address: addr, Label: strings.TrimSpace(e.Label), Priority: e.Priority,
			MonitorID: strings.TrimSpace(e.MonitorID), Drained: e.Drained, Weight: e.Weight, Region: strings.ToUpper(strings.TrimSpace(e.Region)), healthy: true}
		if x.Weight == 0 {
			x.Weight = 1
		}
		if x.Weight < 1 || x.Weight > 1000 {
			return mode, allDown, fallback, nil, "Weight must be between 1 and 1000."
		}
		if mode != "geo" {
			x.Region = ""
		}
		if x.Region != "" && !poolContinents[x.Region] {
			return mode, allDown, fallback, nil, "Region must be one of AF, AN, AS, EU, NA, OC, SA, or empty."
		}
		if len(x.Label) > 64 {
			return mode, allDown, fallback, nil, "An endpoint label can have up to 64 characters."
		}
		if x.Priority == 0 {
			x.Priority = 1
		}
		if x.Priority < 1 || x.Priority > 100 {
			return mode, allDown, fallback, nil, "Priority must be between 1 and 100."
		}
		eps = append(eps, x)
	}
	return mode, allDown, fallback, eps, ""
}

func poolTimes(ttl int64, hold int) (int64, string) {
	if ttl == 0 {
		ttl = 60
	}
	if ttl < 30 || ttl > 300 {
		return 0, "TTL must be between 30 and 300 seconds on your plan."
	}
	if hold < 0 || hold > 86400 {
		return 0, "Hold time must be between 0 and 86400 seconds."
	}
	return ttl, ""
}

// publish works out the pool's answer the way the real controller does, in
// the detail the provider can see.
func (p *pool) publish() {
	if !p.Enabled || p.Locked {
		return
	}
	if p.Forced != "" {
		for _, e := range p.Endpoints {
			if e.ID == p.Forced {
				p.published, p.reason = []string{e.Address}, ""
			}
		}
		return
	}
	best := 0
	var up []*poolEndpoint
	for _, e := range p.Endpoints {
		if e.Drained || !e.healthy {
			continue
		}
		up = append(up, e)
		if best == 0 || e.Priority < best {
			best = e.Priority
		}
	}
	first := 0
	for _, e := range p.Endpoints {
		if first == 0 || e.Priority < first {
			first = e.Priority
		}
	}
	var out []string
	for _, e := range up {
		if p.Mode != "failover" || e.Priority == best {
			out = append(out, e.Address)
		}
	}
	p.reason = ""
	switch {
	case len(out) > 0:
		if p.Mode == "failover" && best != first {
			p.reason = "failover"
		}
	case p.AllDown == "all":
		for _, e := range p.Endpoints {
			out = append(out, e.Address)
		}
		p.reason = "all_down"
	case p.AllDown == "fallback":
		out, p.reason = []string{p.Fallback}, "all_down"
	default:
		out, p.reason = p.published, "all_down"
	}
	sort.Strings(out)
	if p.Type == "CNAME" && len(out) > 1 {
		out = out[:1]
	}
	p.published = out
}

func (p *pool) status() string {
	switch {
	case !p.Enabled:
		return "disabled"
	case len(p.published) == 0:
		return "pending"
	case p.Forced != "":
		return "forced"
	case p.Locked:
		return "locked"
	case p.reason != "":
		return p.reason
	}
	return "healthy"
}

func (p *pool) view(z *zone) map[string]any {
	zoneName, _ := z.data["name"].(string)
	fqdn := p.Name + "." + zoneName
	if p.Name == "@" {
		fqdn = zoneName
	}
	serving := map[string]bool{}
	for _, a := range p.published {
		serving[a] = true
	}
	eps := append([]*poolEndpoint{}, p.Endpoints...)
	sort.SliceStable(eps, func(i, j int) bool {
		if eps[i].Priority != eps[j].Priority {
			return eps[i].Priority < eps[j].Priority
		}
		return eps[i].Address < eps[j].Address
	})
	list := []any{}
	for _, e := range eps {
		v := map[string]any{"id": e.ID, "address": e.Address, "label": e.Label, "priority": e.Priority, "monitorId": e.MonitorID,
			"drained": e.Drained, "healthy": e.healthy, "serving": serving[e.Address], "weight": e.Weight, "region": e.Region,
			"monitorName": "", "monitorState": "", "monitorKind": "", "monitorTarget": ""}
		if e.MonitorID != "" {
			v["monitorName"], v["monitorKind"], v["monitorTarget"], v["monitorState"] = "check "+e.Address, "ping", e.Address, "up"
			if !e.healthy {
				v["monitorState"] = "down"
			}
		}
		list = append(list, v)
	}
	out := map[string]any{"id": p.ID, "zoneId": p.ZoneID, "zoneName": zoneName, "name": p.Name, "fqdn": fqdn, "type": p.Type,
		"ttl": p.TTL, "holdSeconds": p.Hold, "enabled": p.Enabled, "locked": p.Locked, "forcedEndpointId": p.Forced,
		"channelIds": append([]string{}, p.Channels...), "published": append([]string{}, p.published...), "status": p.status(),
		"lastError": "", "endpoints": list, "createTime": now(), "mode": p.Mode, "allDown": p.AllDown, "fallback": p.Fallback, "regions": []any{}}
	if len(p.published) > 0 {
		out["publishedAt"] = now()
	}
	return out
}

func (s *Server) poolDetail(p *pool) map[string]any {
	return map[string]any{"pool": p.view(s.zones[p.ZoneID]), "events": []any{
		map[string]any{"id": "0e000000-0000-4000-8000-000000000001", "kind": "created", "fromAnswers": []string{}, "toAnswers": p.published, "detail": "", "createTime": now()},
	}, "plan": poolPlan()}
}

func poolPlan() map[string]any {
	return map[string]any{"tier": "customer", "maxPools": 10, "maxEndpoints": 5, "minTtl": 30, "maxTtl": 300}
}

func init() {
	register(func(s *Server, w http.ResponseWriter, r *http.Request, p []string) bool {
		if len(p) < 3 || len(p) > 4 || p[0] != "v1" || p[1] != "dns" || p[2] != "pools" {
			return false
		}
		st := pools(s)
		if len(p) == 3 {
			switch r.Method {
			case http.MethodGet:
				if st.closed {
					writeJSON(w, 200, map[string]any{"available": false, "pools": []any{}})
					return true
				}
				list := []any{}
				ids := make([]string, 0, len(st.pools))
				for id := range st.pools {
					ids = append(ids, id)
				}
				sort.Strings(ids)
				for _, id := range ids {
					pl := st.pools[id]
					if z := r.URL.Query().Get("zoneId"); (z == "" || z == pl.ZoneID) && s.zones[pl.ZoneID] != nil {
						list = append(list, pl.view(s.zones[pl.ZoneID]))
					}
				}
				writeJSON(w, 200, map[string]any{"available": true, "plan": poolPlan(), "pools": list})
			case http.MethodPost:
				s.createPool(w, r, st)
			default:
				return false
			}
			return true
		}
		if st.closed {
			apiError(w, 403, 7, poolsClosed)
			return true
		}
		pl := st.pools[p[3]]
		if pl == nil || s.zones[pl.ZoneID] == nil {
			notFound(w, "Pool")
			return true
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, 200, s.poolDetail(pl))
		case http.MethodPut:
			s.updatePool(w, r, pl)
		case http.MethodDelete:
			z := s.zones[pl.ZoneID]
			key := pl.Name + "|" + pl.Type
			delete(z.records, key)
			if r.URL.Query().Get("deleteRecord") != "true" && len(pl.published) > 0 {
				rdata := append([]string{}, pl.published...)
				if pl.Type == "CNAME" {
					rdata[0] += "."
				}
				z.records[key] = &record{Name: pl.Name, Type: pl.Type, TTL: pl.TTL, RData: rdata}
			}
			delete(st.pools, pl.ID)
			writeJSON(w, 200, map[string]any{"success": true})
		default:
			return false
		}
		return true
	})
}

func (s *Server) createPool(w http.ResponseWriter, r *http.Request, st *poolState) {
	var in poolIn
	if !decode(w, r, &in) {
		return
	}
	if st.closed {
		apiError(w, 403, 7, poolsClosed)
		return
	}
	z := s.zones[strings.TrimSpace(in.ZoneID)]
	if z == nil {
		notFound(w, "DNS zone")
		return
	}
	rrtype := strings.ToUpper(strings.TrimSpace(in.Type))
	if rrtype != "A" && rrtype != "AAAA" && rrtype != "CNAME" {
		apiError(w, 400, 3, "A pool can be an A, AAAA or CNAME record.")
		return
	}
	mode, allDown, fallback, eps, msg := in.settings(rrtype)
	if msg != "" {
		apiError(w, 400, 3, msg)
		return
	}
	ttl, msg := poolTimes(int64(in.TTL), in.HoldSeconds)
	if msg != "" {
		apiError(w, 400, 3, msg)
		return
	}
	hold := in.HoldSeconds
	if hold == 0 {
		hold = 300
	}
	name := strings.ToLower(strings.TrimSpace(in.Name))
	if name == "" {
		apiError(w, 400, 3, "A record name is required.")
		return
	}
	for _, other := range st.pools {
		if other.ZoneID == in.ZoneID && other.Name == name && other.Type == rrtype {
			apiError(w, 409, 6, "This record already has a pool.")
			return
		}
	}
	if z.geo[name+"|"+rrtype] != nil {
		apiError(w, 400, 9, "This name has a Geo record. Remove it on the Geo tab before you create a pool here.")
		return
	}
	pl := &pool{ID: s.id(), ZoneID: in.ZoneID, Name: name, Type: rrtype, TTL: ttl, Hold: hold, Enabled: true,
		Channels: in.ChannelIDs, Mode: mode, AllDown: allDown, Fallback: fallback}
	for _, e := range eps {
		e.ID = s.id()
		pl.Endpoints = append(pl.Endpoints, e)
	}
	pl.publish()
	st.pools[pl.ID] = pl
	writeJSON(w, 200, s.poolDetail(pl))
}

func (s *Server) updatePool(w http.ResponseWriter, r *http.Request, pl *pool) {
	var in poolIn
	if !decode(w, r, &in) {
		return
	}
	ttl, msg := poolTimes(int64(in.TTL), in.HoldSeconds)
	if msg != "" {
		apiError(w, 400, 3, msg)
		return
	}
	mode, allDown, fallback, eps, msg := in.settings(pl.Type)
	if msg != "" {
		apiError(w, 400, 3, msg)
		return
	}
	have := map[string]*poolEndpoint{}
	for _, e := range pl.Endpoints {
		have[e.ID] = e
	}
	keep := map[string]bool{}
	for _, e := range eps {
		if e.ID == "" {
			continue
		}
		old := have[e.ID]
		if old == nil {
			apiError(w, 400, 3, "One of the endpoints does not belong to this pool.")
			return
		}
		keep[e.ID] = true
		// A different check or address starts from healthy.
		if old.Address == e.Address && old.MonitorID == e.MonitorID {
			e.healthy = old.healthy
		}
	}
	forced := strings.TrimSpace(in.ForcedEndpointID)
	if forced != "" && !keep[forced] {
		apiError(w, 400, 3, "The forced endpoint is not one of this pool's endpoints.")
		return
	}
	for _, e := range eps {
		if e.ID == "" {
			e.ID = s.id()
		}
	}
	pl.TTL, pl.Hold, pl.Enabled, pl.Locked, pl.Forced = ttl, in.HoldSeconds, in.Enabled, in.Locked, forced
	pl.Channels, pl.Mode, pl.AllDown, pl.Fallback, pl.Endpoints = in.ChannelIDs, mode, allDown, fallback, eps
	pl.publish()
	writeJSON(w, 200, s.poolDetail(pl))
}
