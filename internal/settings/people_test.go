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
		"Someone with a password must": func(s *SignIn) { s.People[0].Group = Readers },
		"must be able to do everyth":   func(s *SignIn) { s.People[0].Off = true },
		"isn't there any more":         func(s *SignIn) { s.Groups = s.Groups[1:] },
		"for new people":               func(s *SignIn) { s.SSO.Newcomer = "gone" },
		"both called":                  func(s *SignIn) { s.People = append(s.People, Owner("ME", "h")) },
		"can be look":                  func(s *SignIn) { s.Groups[1].May = "fly" },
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
