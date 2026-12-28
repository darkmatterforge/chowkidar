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
