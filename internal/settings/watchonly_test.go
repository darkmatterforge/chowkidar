package settings

import "testing"

func TestWatchOnlyDoesNothingByItself(t *testing.T) {
	s := Settings{
		Checks:  []Check{{ID: "a", Action: "restart", StartStopped: true}},
		Agents:  []Agent{{ID: "b", Service: "telegram"}},
		Updates: Updates{Do: "install", Apps: map[string]string{"local/web": "install", "local/db": "ignore"}},
	}
	o := s.WatchOnly()
	if o.Checks[0].Action != "" || o.Checks[0].StartStopped || !o.Agents[0].Off || o.Updates.Do != "tell" ||
		o.Updates.Apps["local/web"] != "tell" ||
		o.Updates.Apps["local/db"] != "ignore" {
		t.Errorf("%+v", o)
	}
	if s.Checks[0].Action != "restart" || s.Agents[0].Off || s.Updates.Apps["local/web"] != "install" {
		t.Errorf("what is saved must stay as it was: %+v", s)
	}
}
