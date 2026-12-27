package settings

import (
	"strings"
	"testing"
)

func signIn() SignIn {
	s := defaultSignIn()
	s.SSO.On, s.SSO.Issuer = true, "https://id"
	s.Groups = append(s.Groups, AccessGroup{ID: "ops", Name: "Operators", May: MayAct, From: []string{"ops"}})
	s.Groups[0].From = []string{"admins"}
	s.People = []Person{Owner("me", "hash")}
	return s
}

func TestTheStrongestLinkedGroupWins(t *testing.T) {
	s, ann := signIn(), Person{Issuer: "https://id", Subject: "1", Group: Readers}
	for theirs, want := range map[string]string{"": Readers, "x": Readers, "ops": "ops", "ops admins": Admins, "ADMINS": Admins} {
		if g, linked := s.Place(ann, strings.Fields(theirs)); g.ID != want || linked != (want != Readers) {
			t.Errorf("%q: %s %v, want %s", theirs, g.ID, linked, want)
		}
	}
	// chosen by a person it stays, but one that came from there goes with it
	ann.Group = "ops"
	if g, _ := s.Place(ann, nil); g.ID != "ops" {
		t.Error(g)
	}
	ann.Linked = true
	if g, _ := s.Place(ann, nil); g.ID != Readers {
		t.Error("left the group there, and still in it here:", g)
	}
	// the groups of someone with a password are nobody else's business
	if g, _ := s.Place(s.People[0], []string{"ops"}); g.ID != Admins {
		t.Error(g)
	}
}

func TestNobodyComesInWhenSignOnIsOffOrMoved(t *testing.T) {
	s, ann := signIn(), Person{Issuer: "https://id", Subject: "1", Group: Admins}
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
		"with a password needs full access": func(s *SignIn) { s.People[0].Group = Readers },
		"needs full access, so that":        func(s *SignIn) { s.People[0].Off = true },
		"no longer exists":                  func(s *SignIn) { s.Groups = s.Groups[1:] },
		"for new users":                     func(s *SignIn) { s.SSO.Newcomer = "gone" },
		"already in use":                    func(s *SignIn) { s.People = append(s.People, Owner("ME", "h")) },
		"can be look":                       func(s *SignIn) { s.Groups[1].May = "fly" },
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
	s.People = append(s.People, Person{ID: "two", Name: "Me", Issuer: "https://id", Subject: "7", Group: Admins, Linked: true})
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
		t.Error("one person, one group")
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
