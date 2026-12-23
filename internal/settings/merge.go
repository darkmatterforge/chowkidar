package settings

import "chowkidar/internal/secret"

// KeepSecrets puts back what a form never saw: masked values that came back unchanged,
// and the values that are never sent at all. Things are matched by their ID.
func (s *Settings) KeepSecrets(old Settings) {
	s.SignIn.Hash = old.SignIn.Hash
	for i := range s.Hosts {
		h, was := &s.Hosts[i], find(old.Hosts, func(o Host) bool { return o.ID == s.Hosts[i].ID })
		h.CA, h.Cert, h.Key = h.CA.Or(was.CA), h.Cert.Or(was.Cert), h.Key.Or(was.Key)
	}
	for i := range s.Agents {
		was := find(old.Agents, func(o Agent) bool { return o.ID == s.Agents[i].ID })
		for k, v := range s.Agents[i].Details {
			s.Agents[i].Details[k] = v.Or(was.Details[k])
		}
	}
	for i := range s.Logins {
		s.Logins[i].Password = s.Logins[i].Password.Or(find(old.Logins, func(o Login) bool { return o.ID == s.Logins[i].ID }).Password)
	}
	for i := range s.Registries {
		s.Registries[i].Password = s.Registries[i].Password.Or(find(old.Registries, func(o Registry) bool { return o.ID == s.Registries[i].ID }).Password)
	}
	for i := range s.Checks {
		c := &s.Checks[i]
		c.Target.Beat = find(old.Checks, func(o Check) bool { return o.ID == c.ID }).Target.Beat
		if c.Kind == "heartbeat" && c.Target.Beat == "" {
			c.Target.Beat = secret.New()
		}
	}
}

func find[T any](list []T, is func(T) bool) (none T) {
	for _, v := range list {
		if is(v) {
			return v
		}
	}
	return none
}
