package world

import (
	"sort"
	"strings"
)

// groupSep is what splits a session's name into its group and the rest.
const groupSep = ": "

// SplitName reads a name its owner gave a session as "group: rest": the
// text before its first ": " and the text after it, each trimmed. ok is
// false, and so the name groups nothing, unless both are not empty.
// Groups are compared exactly, so "Auth" and "auth" are two.
func SplitName(name string) (group, rest string, ok bool) {
	g, r, found := strings.Cut(name, groupSep)
	g, r = strings.TrimSpace(g), strings.TrimSpace(r)
	return g, r, found && g != "" && r != ""
}

// Group is the sessions of a project that their owners named into one,
// as SplitName reads the names. Only sessions in a terminal belong to
// one: those the list shows in the project.
type Group struct {
	Name     string
	Sessions []*Session // newest started first, as the project's are
}

// Group is the name of the group the session is in, "" for none. Only a
// name its owner gave puts a session in one, never a title Claude Code
// generated.
func (s *Session) Group() string {
	if !s.Named {
		return ""
	}
	if g, _, ok := SplitName(s.Title); ok {
		return g
	}
	return ""
}

// Short is what a grouped session is called under its group's heading:
// the name after the group's. A session in none is called as Label says.
func (s *Session) Short() string {
	if s.Named {
		if _, r, ok := SplitName(s.Title); ok {
			return r
		}
	}
	return s.Label()
}

// groupSessions splits a project's sessions, already in their order, into
// those in no group and its groups, which come in NameLess order whatever
// their sessions are doing.
func groupSessions(ss []*Session) (loose []*Session, groups []*Group) {
	byName := map[string]*Group{}
	for _, s := range ss {
		name := s.Group()
		if name == "" {
			loose = append(loose, s)
			continue
		}
		g := byName[name]
		if g == nil {
			g = &Group{Name: name}
			byName[name] = g
			groups = append(groups, g)
		}
		s.Grouped = g
		g.Sessions = append(g.Sessions, s)
	}
	sort.Slice(groups, func(i, j int) bool { return NameLess(groups[i].Name, groups[j].Name) })
	return loose, groups
}
