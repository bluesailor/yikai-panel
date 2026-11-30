package main

import "testing"

func TestParseOptions(t *testing.T) {
	for _, option := range []string{"--scan-phpstudy", "--import-phpstudy"} {
		if _, err := parse([]string{option, "unused"}); err == nil {
			t.Fatalf("removed feature still accepted: %s", option)
		}
	}
	a, e := parse([]string{"--root=D:/test", "--create-site", "demo", "--no-auto-install"})
	if e != nil || a.values["root"] != "D:/test" || a.values["create-site"] != "demo" || !a.flags["no-auto-install"] {
		t.Fatal(a, e)
	}
	for _, args := range [][]string{{"--unknown"}, {"--root"}, {"--root", "--start"}, {"--root=a", "--root=b"}, {"--start=yes"}} {
		if _, e = parse(args); e == nil {
			t.Fatal("accepted", args)
		}
	}
}
