package network

import (
	"slices"
	"testing"
)

func TestState(t *testing.T) {
	var s State
	if !s.Online() {
		t.Error("the zero State is offline")
	}
	var got []bool
	var stopSecond func()
	stop := s.Watch(func(online bool) {
		got = append(got, online)
		stopSecond()
	})
	stopSecond = s.Watch(func(bool) { t.Error("a stopped watcher was called") })
	s.Set(true) // no news
	s.Set(false)
	s.Set(false)
	if s.Online() {
		t.Error("Online after Set(false)")
	}
	s.Set(true)
	stop()
	stop()
	s.Set(false)
	if want := []bool{false, true}; !slices.Equal(got, want) {
		t.Errorf("told %v, want %v", got, want)
	}
}
