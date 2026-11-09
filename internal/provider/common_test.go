/*
Copyright 2026 Oreon IT.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package provider

import "testing"

func TestQuota(t *testing.T) {
	for in, want := range map[string]int64{
		"none": -3, "1 GB": 1 << 30, "512MB": 512 << 20, "1.5 GB": 3 << 29, "2048": 2048, "5 tb": 5 << 40,
	} {
		got, err := parseQuota(in)
		if err != nil || got != want {
			t.Errorf("parseQuota(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := parseQuota("lots"); err == nil {
		t.Error("parseQuota(lots) succeeded")
	}
	for in, want := range map[int64]string{-3: "none", 1 << 30: "1 GB", 3 << 29: "1536 MB", 100: "100 B"} {
		if got := formatQuota(in); got != want {
			t.Errorf("formatQuota(%d) = %q; want %q", in, got, want)
		}
	}
}

func TestPermissions(t *testing.T) {
	if n := permissionsToBits([]string{"read", "share"}); n != 17 {
		t.Errorf("read+share = %d", n)
	}
	if s := bitsToPermissions(31); len(s.Elements()) != 5 {
		t.Errorf("31 = %v", s)
	}
}

func TestSameConfigValue(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"yes", "1", true}, {"no", "0", true}, {"yes", "0", false}, {"14", "14", true}, {"14", "15", false}, {"", "0", false}} {
		if got := sameConfigValue(c.a, c.b); got != c.want {
			t.Errorf("sameConfigValue(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
