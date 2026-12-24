package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	serveRangeLimit    = 8
	serveBadRange      = "Укажите от 2 до 8 последовательных портов. Входные и локальные порты должны быть от 1 до 65535."
	serveRangePartial  = "Диапазон применён не полностью. Проверьте текущие правила и объявления сервисов перед повтором."
	serveRangeRestored = "Добавленные правила удалены. Исходные настройки Serve проверены."
)

// Expand only new rules. Every port, including those in the middle of a
// range, passes through the same endpoint and LAN checks as a single add.
func (s *Service) serveChanges(st *serveState, snap, p M) ([]serveChange, error) {
	end, ranged := p["port_end"]
	if ranged {
		if gs(p, "operation") != "add" {
			return nil, E(serveBadRequest)
		}
		p = maps.Clone(p)
		delete(p, "port_end")
	}
	first, err := st.change(p)
	if err != nil {
		return nil, err
	}
	changes := []serveChange{first}
	if ranged {
		switch end.(type) {
		case int, float64:
		default:
			return nil, E(serveBadRange)
		}
		r := first.rule
		if r.Service != "" && st.vips[r.Service] == nil && contains(st.advertised, r.Service) {
			// An orphan advertisement cannot safely be drained on rollback.
			return nil, E(serveReadOnly, 409)
		}
		span := servePort(fmt.Sprint(end)) - r.Port
		parts := serveTargetRE.FindStringSubmatch(r.Target)
		if span < 1 || span >= serveRangeLimit || parts == nil || servePort(parts[3])+span > 65535 {
			return nil, E(serveBadRange)
		}
		for i := 1; i <= span; i++ {
			p["port"] = r.Port + i
			p["target"] = parts[1] + "://" + parts[2] + ":" + strconv.Itoa(servePort(parts[3])+i) + parts[4]
			c, err := st.change(p)
			if err != nil {
				return nil, err
			}
			changes = append(changes, c)
		}
	}
	for _, c := range changes {
		if err := s.checkServeAgainstLAN(snap, c); err != nil {
			return nil, err
		}
	}
	return changes, nil
}

func (st *serveState) configRevision(config M, advertised []string) string {
	// A daemon may return either null or {} after the final removal.
	if len(config) == 0 {
		config = nil
	}
	if len(advertised) == 0 {
		advertised = nil
	}
	return policyRevision(M{"identity": st.identity, "config": config, "advertised": advertised})
}

// Predict the exact change to the status JSON, including automatic service
// advertisement. Copy only the affected branch. Never submit this JSON, or
// replace a configuration that can contain private handlers or active Funnel.
func (st *serveState) addedRevision(r serveRule) string {
	child := func(parent M, key string) M {
		m := M{}
		maps.Copy(m, gm(parent, key))
		parent[key] = m
		return m
	}
	cfg := M{}
	maps.Copy(cfg, st.config)
	scope, advertised := cfg, st.advertised
	if r.Service != "" {
		scope = child(child(cfg, "Services"), r.Service)
		if !contains(advertised, r.Service) {
			advertised = append(slices.Clone(advertised), r.Service)
		}
	}
	port := strconv.Itoa(r.Port)
	tcp := child(scope, "TCP")
	if r.web() {
		tcp[port] = M{strings.ToUpper(r.Protocol): true}
		host := child(child(scope, "Web"), st.host(r.Service)+":"+port)
		child(host, "Handlers")[r.Path] = M{"Proxy": r.Target}
	} else {
		h := M{"TCPForward": strings.TrimPrefix(r.Target, "tcp://")}
		if r.tls() {
			h["TerminateTLS"] = st.host(r.Service)
		}
		if r.ProxyProtocol != 0 {
			h["ProxyProtocol"] = r.ProxyProtocol
		}
		tcp[port] = h
	}
	return st.configRevision(cfg, advertised)
}

func (s *Service) applyServeRange(initial *serveState, changes []serveChange, log func(string)) (*serveState, error) {
	revisions := []string{initial.revision}
	var after *serveState
	for i, c := range changes {
		snap, before, err := s.readServe()
		if err != nil || !before.enabled || before.revision != revisions[i] {
			if i == 0 {
				return nil, E(serveChanged, 409)
			}
			return nil, E(serveRangePartial, 409)
		}
		if err = s.checkServeAgainstLAN(snap, c); err == nil {
			after, err = s.writeServe(c, log)
		}
		if err != nil {
			if !s.undoServeRange(initial, changes[:i], revisions, log) {
				return nil, E(serveRangePartial, 409)
			}
			if i > 0 {
				log(serveRangeRestored)
			}
			return nil, err
		}
		if after.revision != before.addedRevision(c.rule) {
			// An unplanned change makes automatic removal unsafe.
			return nil, E(serveRangePartial, 409)
		}
		revisions = append(revisions, after.revision)
	}
	return after, nil
}

// Undo only confirmed additions in reverse order. Even a failed CLI command
// may have modified preferences. Stop if the state differs from the last
// confirmed revision, or if a removal does not restore its predecessor.
func (s *Service) undoServeRange(initial *serveState, done []serveChange, revisions []string, log func(string)) bool {
	_, st, err := s.readServe()
	if err != nil || !st.enabled || st.revision != revisions[len(done)] {
		return false
	}
	for i := len(done) - 1; i >= 0; i-- {
		c := done[i]
		if !c.confirmed(st) {
			return false
		}
		r := c.rule
		if i == 0 && r.Service != "" && initial.vips[r.Service] == nil {
			// This job created the service and advertised it. Never pause an
			// existing service or one with extra endpoints.
			drain, err := st.change(M{"operation": "drain", "service": r.Service, "revision": st.revision})
			if err != nil {
				return false
			}
			expected := st.configRevision(st.config, initial.advertised)
			st, err = s.writeServe(drain, log)
			if err != nil || st.revision != expected {
				return false
			}
		}
		remove, err := st.change(M{"operation": "remove", "revision": st.revision, "service": r.Service,
			"protocol": r.Protocol, "port": r.Port, "path": r.Path})
		if err != nil {
			return false
		}
		st, err = s.writeServe(remove, log)
		if err != nil || st.revision != revisions[i] {
			return false
		}
	}
	return true
}
