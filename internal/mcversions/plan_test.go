package mcversions

import (
	"reflect"
	"testing"
)

var paper = Loader{ID: "PAPER", Name: "Paper"}
var forge = Loader{ID: "FORGE", Name: "Forge", Modded: true}

func paperBuild() Build {
	return Build{ID: 1, Name: "#120", Installation: [][]Step{{
		{Type: "download", URL: "https://fill-data.papermc.io/v1/objects/abc/paper-1.21.4-120.jar", File: "server.jar", Size: 10},
		{Type: "download", URL: "https://piston-data.mojang.com/v1/objects/def/server.jar", File: "cache/original.jar", Size: 10},
	}}}
}

func forgeBuild() Build {
	return Build{ID: 2, Name: "47.4.29", Installation: [][]Step{
		{{Type: "download", URL: "https://files.mcjars.app/forge/1.20.1/47.4.29/1/server.jar.zip", File: "server.jar.zip", Size: 10}, {Type: "remove", Location: "libraries"}},
		{{Type: "unzip", File: "server.jar.zip", Location: "."}},
		{{Type: "remove", Location: "server.jar.zip"}},
	}}
}

func TestPlanPaper(t *testing.T) {
	got, err := Plan(paperBuild(), paper, "server.jar")
	if err != nil {
		t.Fatal(err)
	}
	want := []Action{
		{Kind: ActDelete, Root: "/", File: "unix_args.txt", Optional: true},
		{Kind: ActPull, Root: "/", File: "server.jar", URL: "https://fill-data.papermc.io/v1/objects/abc/paper-1.21.4-120.jar"},
		{Kind: ActPull, Root: "/cache", File: "original.jar", URL: "https://piston-data.mojang.com/v1/objects/def/server.jar"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestPlanForgeWithCustomJar(t *testing.T) {
	got, err := Plan(forgeBuild(), forge, "forge.jar")
	if err != nil {
		t.Fatal(err)
	}
	want := []Action{
		{Kind: ActPull, Root: "/", File: "server.jar.zip", URL: "https://files.mcjars.app/forge/1.20.1/47.4.29/1/server.jar.zip"},
		{Kind: ActDelete, Root: "/", File: "libraries", Optional: true},
		{Kind: ActDecompress, Root: "/", File: "server.jar.zip"},
		{Kind: ActDelete, Root: "/", File: "server.jar.zip", Optional: true},
		{Kind: ActDelete, Root: "/", File: "forge.jar", Optional: true},
		{Kind: ActRename, Root: "/", File: "server.jar", To: "forge.jar"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestPlanUnzipInSubfolder(t *testing.T) {
	b := Build{Installation: [][]Step{{{Type: "unzip", File: "mods/pack.zip", Location: "mods"}}}}
	got, err := Plan(b, forge, "server.jar")
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != (Action{Kind: ActDecompress, Root: "/mods", File: "pack.zip"}) {
		t.Fatalf("got %+v", got[0])
	}
}

func TestPlanRejectsUnsafeSteps(t *testing.T) {
	bad := []Step{
		{Type: "download", URL: "http://example.com/a.jar", File: "server.jar"},
		{Type: "download", URL: "https://user:pw@example.com/a.jar", File: "server.jar"},
		{Type: "download", URL: "https://example.com/a.jar", File: "../server.jar"},
		{Type: "download", URL: "https://example.com/a.jar", File: "/etc/passwd"},
		{Type: "download", URL: "https://example.com/a.jar", File: "a\\b.jar"},
		{Type: "remove", Location: "."},
		{Type: "remove", Location: "world/../.."},
		{Type: "unzip", File: "other/x.zip", Location: "mods"},
		{Type: "exec", File: "x"},
	}
	for _, s := range bad {
		if _, err := Plan(Build{Installation: [][]Step{{s}}}, paper, "server.jar"); err == nil {
			t.Errorf("step %+v was accepted", s)
		}
	}
	if _, err := Plan(Build{}, paper, "server.jar"); err == nil {
		t.Error("a build without steps was accepted")
	}
	for _, jar := range []string{"", "../x.jar", "/abs.jar", "."} {
		if _, err := Plan(paperBuild(), paper, jar); err == nil {
			t.Errorf("jar %q was accepted", jar)
		}
	}
}

func TestJavaOf(t *testing.T) {
	for in, want := range map[string]int{
		"ghcr.io/pterodactyl/yolks:java_21": 21,
		"Java 17":                           17,
		"ghcr.io/parkervcp/yolks:java_8":    8,
		"eclipse-temurin:21-jre":            0,
		"Java-11":                           11,
	} {
		if got := JavaOf(in); got != want {
			t.Errorf("JavaOf(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestPickImage(t *testing.T) {
	images := []Image{
		{"Java 8", "ghcr.io/pterodactyl/yolks:java_8"},
		{"Java 17", "ghcr.io/pterodactyl/yolks:java_17"},
		{"Java 21", "ghcr.io/pterodactyl/yolks:java_21"},
	}
	cases := []struct {
		current string
		want    int
		image   string
		ok      bool
	}{
		{"ghcr.io/pterodactyl/yolks:java_21", 21, "", true},
		{"ghcr.io/pterodactyl/yolks:java_17", 21, "ghcr.io/pterodactyl/yolks:java_21", true},
		{"ghcr.io/pterodactyl/yolks:java_21", 8, "ghcr.io/pterodactyl/yolks:java_8", true},
		{"ghcr.io/pterodactyl/yolks:java_21", 16, "", true},
		{"ghcr.io/pterodactyl/yolks:java_8", 16, "ghcr.io/pterodactyl/yolks:java_17", true},
		{"ghcr.io/pterodactyl/yolks:java_21", 25, "", false},
		{"ghcr.io/pterodactyl/yolks:java_21", 0, "", true},
	}
	for _, c := range cases {
		image, ok := PickImage(images, c.current, c.want)
		if image != c.image || ok != c.ok {
			t.Errorf("PickImage(%s, %d) = %q, %v; want %q, %v", c.current, c.want, image, ok, c.image, c.ok)
		}
	}
}
