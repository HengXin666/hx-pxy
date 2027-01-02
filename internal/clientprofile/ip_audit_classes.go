package clientprofile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"sort"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/ipaudit"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// The class groups: one select group per ipaudit.Classes entry, members
// best score first, added after every layer so users can select them and
// route rules to them. They exist once any node has a summary, empty ones
// hold only REJECT so a rule pointing there never leaks to DIRECT. The data
// plane applies again only when a group's members changed

type classGroup struct {
	name    string
	members []string
}

type classSnapshot struct {
	loaded    bool
	groups    []classGroup
	signature string
}

// IPAuditClass is GET /ip-audit/classes: one automatic group
type IPAuditClass struct {
	ipaudit.ClassInfo
	Count int `json:"count"`
}

func buildClasses(records []store.ClientIPAuditRecord) classSnapshot {
	snapshot := classSnapshot{loaded: true}
	if len(records) == 0 {
		return snapshot
	}
	sorted := append([]store.ClientIPAuditRecord{}, records...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Score != sorted[j].Score {
			return sorted[i].Score > sorted[j].Score
		}
		return sorted[i].Node < sorted[j].Node
	})
	members := map[ipaudit.Class][]string{}
	for _, record := range sorted {
		for _, class := range recordClasses(record) {
			members[class] = append(members[class], record.Node)
		}
	}
	hash := sha256.New()
	for _, info := range ipaudit.Classes {
		group := classGroup{name: info.Group, members: members[info.ID]}
		snapshot.groups = append(snapshot.groups, group)
		hash.Write([]byte(group.name + "\x00" + strings.Join(group.members, "\x00") + "\x01"))
	}
	snapshot.signature = hex.EncodeToString(hash.Sum(nil))
	return snapshot
}

func recordClasses(record store.ClientIPAuditRecord) []ipaudit.Class {
	tags := make([]ipaudit.Tag, 0, len(record.Tags))
	for _, tag := range record.Tags {
		tags = append(tags, ipaudit.Tag(tag))
	}
	return ipaudit.Classify(ipaudit.IPType(record.Type), ipaudit.Grade(record.Grade), tags)
}

// recordBand is the purity band of one stored summary
func recordBand(record store.ClientIPAuditRecord) ipaudit.Band {
	return ipaudit.BandOf(ipaudit.IPType(record.Type), ipaudit.Origin(record.Origin), ipaudit.Grade(record.Grade))
}

// classGroups is what the next compile adds; the first call loads them
// from the store so a restart compiles the groups rules may name
func (s *Service) classGroups(ctx context.Context) []classGroup {
	runner := s.ipAudit
	if runner == nil {
		return nil
	}
	runner.mu.Lock()
	loaded := runner.classes.loaded
	runner.mu.Unlock()
	if !loaded {
		records, err := runner.store.ListClientIPAudits(ctx)
		if err != nil {
			s.logger.Warn("load ip audit classes failed", "component", "ipaudit", "error", err)
			return nil
		}
		snapshot := buildClasses(records)
		runner.mu.Lock()
		if !runner.classes.loaded {
			runner.classes = snapshot
		}
		runner.mu.Unlock()
	}
	runner.mu.Lock()
	defer runner.mu.Unlock()
	return runner.classes.groups
}

// rebuildClassGroups applies again when the members changed since the
// last compile; on a failed apply the previous groups stay
func (s *Service) rebuildClassGroups(ctx context.Context) {
	runner := s.ipAudit
	if !runner.classesDirty.Swap(false) {
		return
	}
	records, err := runner.store.ListClientIPAudits(ctx)
	if err != nil {
		s.logger.Warn("load ip audit classes failed", "component", "ipaudit", "error", err)
		return
	}
	next := buildClasses(records)
	s.mu.Lock()
	defer s.mu.Unlock()
	runner.mu.Lock()
	previous := runner.classes
	if previous.loaded && previous.signature == next.signature {
		runner.mu.Unlock()
		return
	}
	runner.classes = next
	runner.mu.Unlock()
	if err := s.apply(ctx, ""); err != nil {
		s.logger.Warn("apply ip audit class groups failed", "component", "ipaudit", "error", err)
		runner.mu.Lock()
		runner.classes = previous
		runner.mu.Unlock()
		runner.classesDirty.Store(true)
		return
	}
	s.bump()
	s.logger.Info("ip audit class groups rebuilt", "component", "ipaudit")
}

// addClassGroups appends the class groups to a composed config. A name the
// profile already uses keeps the profile's entry; members a provider holds
// are matched by an anchored filter on include-all-providers
func addClassGroups(config map[string]any, groups []classGroup) {
	if len(groups) == 0 {
		return
	}
	inline, taken := map[string]bool{}, map[string]bool{}
	for _, proxy := range asList(config["proxies"]) {
		inline[itemName(proxy)], taken[itemName(proxy)] = true, true
	}
	list := asList(config["proxy-groups"])
	for _, group := range list {
		taken[itemName(group)] = true
	}
	providers, _ := config["proxy-providers"].(map[string]any)
	for _, group := range groups {
		if taken[group.name] {
			continue
		}
		proxies, provided := []any{}, []string{}
		for _, member := range group.members {
			switch {
			case inline[member]:
				proxies = append(proxies, member)
			case len(providers) > 0:
				provided = append(provided, regexp.QuoteMeta(member))
			}
		}
		entry := map[string]any{"name": group.name, "type": "select"}
		if len(provided) > 0 {
			entry["include-all-providers"] = true
			entry["filter"] = "^(?:" + strings.Join(provided, "|") + ")$"
		} else if len(proxies) == 0 {
			proxies = []any{"REJECT"}
		}
		if len(proxies) > 0 {
			entry["proxies"] = proxies
		}
		list = append(list, entry)
	}
	config["proxy-groups"] = list
}

// IPAuditClasses lists the automatic groups with how many nodes each holds
func (s *Service) IPAuditClasses(ctx context.Context) ([]IPAuditClass, error) {
	records := []store.ClientIPAuditRecord{}
	if s.ipAudit != nil {
		var err error
		if records, err = s.ipAudit.store.ListClientIPAudits(ctx); err != nil {
			return nil, err
		}
	}
	snapshot := buildClasses(records)
	classes := make([]IPAuditClass, 0, len(ipaudit.Classes))
	for index, info := range ipaudit.Classes {
		class := IPAuditClass{ClassInfo: info}
		if index < len(snapshot.groups) {
			class.Count = len(snapshot.groups[index].members)
		}
		classes = append(classes, class)
	}
	return classes, nil
}
