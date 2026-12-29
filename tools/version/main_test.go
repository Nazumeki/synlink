package main

import "testing"

func TestResolve(t *testing.T) {
	for ref, want := range map[string]build{
		"refs/tags/v0.1.0":          {"v0.1.0", "0.1.0", false},
		"refs/tags/v12.3.4-rc.1":    {"v12.3.4-rc.1", "12.3.4", true},
		"refs/tags/v1.0.0-beta-x.0": {"v1.0.0-beta-x.0", "1.0.0", true},
		"refs/heads/v1.2.3":         {"dev-0123456789ab", "0.0.0", false},
		"refs/pull/1/merge":         {"dev-0123456789ab", "0.0.0", false},
	} {
		got, err := resolve(ref, "0123456789abcdef")
		if err != nil || got != want {
			t.Errorf("resolve(%q) = %+v, %v, want %+v", ref, got, err, want)
		}
	}
}

func TestRejectInvalidTags(t *testing.T) {
	for _, tag := range []string{"", "1.2.3", "version", "v1", "v1.2", "v01.2.3", "v1.2.3-",
		"v1.2.3-rc.01", "v1.2.3+build", "v1.2.3/other", "v1.2.3\nprerelease=false"} {
		if _, err := resolve("refs/tags/"+tag, "0123456789abcdef"); err == nil {
			t.Errorf("accepted release tag %q", tag)
		}
	}
}
