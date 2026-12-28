package settings

import (
	"gopkg.in/yaml.v3"
)

// fromOne reads a sign-in that was saved when there was one account for everyone. Whoever
// has it stays an admin.
func (s *SignIn) fromOne(doc []byte) {
	var one struct {
		SignIn struct{ User, Hash string }
	}
	if len(s.People) > 0 || yaml.Unmarshal(doc, &one) != nil || one.SignIn.User == "" || one.SignIn.Hash == "" {
		return
	}
	s.People = []Person{Owner(one.SignIn.User, one.SignIn.Hash)}
}

// fromGroups reads a sign-in that was saved when roles were groups people could make: each
// person gets what their group could do, and the groups there that led to it map to that role.
func (s *SignIn) fromGroups(doc []byte) {
	var old struct {
		SignIn struct {
			Groups []struct {
				ID, May string
				From    []string
			}
			People []struct{ ID, Group string }
			SSO    struct{ Newcomer string }
		}
	}
	if yaml.Unmarshal(doc, &old) != nil || len(old.SignIn.Groups) == 0 {
		return
	}
	may := map[string]string{}
	s.SSO.Roles = map[string][]string{}
	for _, g := range old.SignIn.Groups {
		may[g.ID] = g.May
		s.SSO.Roles[g.May] = append(s.SSO.Roles[g.May], g.From...)
	}
	for i, p := range old.SignIn.People {
		s.People[i].May = may[p.Group]
	}
	s.SSO.Newcomer = may[old.SignIn.SSO.Newcomer]
}
