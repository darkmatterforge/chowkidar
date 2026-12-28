package settings

import (
	"strings"
	"testing"
)

func signIn() SignIn {
	s := defaultSignIn()
	s.SSO.On, s.SSO.Issuer = true, "https://id"
	s.SSO.Roles = map[string][]string{MayAct: {"ops"}, MayAll: {"admins"}}
	s.People = []Person{Owner("me", "hash")}
	return s
}

func TestTheStrongestMappedRoleWins(t *testing.T) {
	s, ann := signIn(), Person{Issuer: "https://id", Subject: "1", May: MayLook}
	for theirs, want := range map[string]string{"": MayLook, "x": MayLook, "ops": MayAct, "ops admins": MayAll, "ADMINS": MayAll} {
		if role, linked := s.Role(ann, strings.Fields(theirs)); role != want || linked != (want != MayLook) {
			t.Errorf("%q: %s %v, want %s", theirs, role, linked, want)
		}
	}
	// chosen by a person it stays, but one that came from there goes with it
	ann.May = MayAct
	if role, _ := s.Role(ann, nil); role != MayAct {
		t.Error(role)
	}
	ann.Linked = true
	if role, _ := s.Role(ann, nil); role != MayLook {
		t.Error("left the group there, and still has its role here:", role)
	}
	// the groups of someone with a password are nobody else's business
	if role, _ := s.Role(s.People[0], []string{"ops"}); role != MayAll {
		t.Error(role)
	}
}

func TestNobodyComesInWhenSignOnIsOffOrMoved(t *testing.T) {
	s, ann := signIn(), Person{Issuer: "https://id", Subject: "1", May: MayAll}
	if s.May(ann, nil) != MayAll {
		t.Error("she may")
	}
	s.SSO.Issuer = "https://other"
	if s.May(ann, nil) != "" {
		t.Error("another server's people are strangers")
	}
	s.SSO.Issuer, s.SSO.On = "https://id", false
	if s.May(ann, nil) != "" {
		t.Error("it is off")
	}
}

func TestSignInProblems(t *testing.T) {
	for want, spoil := range map[string]func(*SignIn){
		"with a password needs full access": func(s *SignIn) { s.People[0].May = MayLook },
		"needs full access, so that":        func(s *SignIn) { s.People[0].Off = true },
		"The role of me":                    func(s *SignIn) { s.People[0].May = "" },
		"groups map to":                     func(s *SignIn) { s.SSO.Roles["fly"] = nil },
		"The default role":                  func(s *SignIn) { s.SSO.Newcomer = "gone" },
		"already in use":                    func(s *SignIn) { s.People = append(s.People, Owner("ME", "h")) },
	} {
		s := full()
		s.SignIn = signIn()
		s.SignIn.SSO.ClientID = "c"
		if p := s.Problems(); len(p) > 0 {
			t.Fatal(p)
		}
		spoil(&s.SignIn)
		if p := strings.Join(s.Problems(), " "); !strings.Contains(p, want) {
			t.Errorf("want %q in %q", want, p)
		}
	}
}

func TestTheOneAccountOfBeforeIsAnAdmin(t *testing.T) {
	s := defaultSignIn()
	s.fromOne([]byte("signin:\n  user: ashish\n  hash: $2a$x\n"))
	if len(s.People) != 1 || s.People[0].Name != "ashish" || s.People[0].Hash != "$2a$x" || s.May(s.People[0], nil) != MayAll {
		t.Errorf("%+v", s.People)
	}
	s = defaultSignIn()
	s.fromOne([]byte("signin: {}"))
	if len(s.People) != 0 {
		t.Error("nobody signed up yet")
	}
}

func TestTheSameNameBecomesOnePerson(t *testing.T) {
	s := signIn()
	id := s.People[0].ID
	s.People = append(s.People, Person{ID: "two", Name: "Me", Issuer: "https://id", Subject: "7", May: MayAll, Linked: true})
	came := Person{Name: "Me", Issuer: "https://id", Subject: "7"}

	if _, may := s.Admit(came, []string{"ops"}); may != MayAct || len(s.People) != 2 {
		t.Errorf("they may do less there, so it may be someone else: %+v", s.People)
	}
	p, may := s.Admit(came, []string{"admins"})
	if len(s.People) != 1 || p.ID != id || p.Subject != "7" || p.Hash != "hash" || p.Name != "me" || may != MayAll {
		t.Fatalf("%+v %s", s.People, may)
	}
	// both ways in keep working and may do the same, whatever happens on that server
	if s.May(p, nil) != MayAll || s.May(p, []string{}) != MayAll {
		t.Error("one person, one role")
	}
	if again, _ := s.Admit(came, []string{}); again != p || len(s.People) != 1 {
		t.Errorf("%+v", s.People)
	}
	s.SSO.On = false
	if s.May(p, nil) != MayAll || s.May(p, []string{}) != "" {
		t.Error("only the password works while it is off")
	}
	if p := (Settings{SignIn: s}).Problems(); strings.Contains(strings.Join(p, " "), "password") {
		t.Error(p)
	}
	s.SSO.On = true
	// a second one there with that name is someone else
	if other, _ := s.Admit(Person{Name: "me", Issuer: "https://id", Subject: "8"}, []string{"admins"}); other.ID == id {
		t.Error("two people became one")
	}
}

func TestGroupsBecomeRoles(t *testing.T) {
	s := SignIn{People: []Person{{Name: "me"}, {Name: "guest"}}}
	s.fromGroups([]byte(`signin:
  groups: [{id: admin, may: everything, from: [admins]}, {id: read-only, may: look}, {id: x, may: act, from: [ops]}]
  people: [{id: a, group: admin}, {id: b, group: x}]
  sso: {newcomer: read-only}
`))
	if s.People[0].May != MayAll || s.People[1].May != MayAct || s.SSO.Newcomer != MayLook || s.SSO.Roles[MayAct][0] != "ops" || s.SSO.Roles[MayAll][0] != "admins" {
		t.Errorf("%+v", s)
	}
}
