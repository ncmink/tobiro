package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestPublishSetupScriptPrefillsAndQuotes(t *testing.T) {
	a := &App{}
	view, err := a.GetPublishSetupScript(PublishSetupInput{
		Platform: "darwin",
		Name:     "Kube MCP",
		Hostname: "MCP.Example.com",
		Origin:   "http://127.0.0.1:17890",
		Path:     "/mcp",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--name 'kube-mcp'", "--hostname 'mcp.example.com'", "--origin 'http://127.0.0.1:17890'", "--path '/mcp'"} {
		if !strings.Contains(view.PasteCommand, want) {
			t.Fatalf("paste command missing %q:\n%s", want, view.PasteCommand)
		}
	}
	if _, err := exec.LookPath("bash"); err == nil {
		cmd := exec.Command("bash", "-n")
		cmd.Stdin = strings.NewReader(view.PasteCommand)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("paste command is not valid bash: %v\n%s", err, out)
		}
	}
}

func TestPublishSetupScriptRejectsUnsafeInput(t *testing.T) {
	a := &App{}
	cases := []PublishSetupInput{
		{Platform: "darwin", Origin: "http://10.0.0.5:80"},
		{Platform: "darwin", Origin: "http://127.0.0.1:80", Hostname: "x.com; rm -rf ~"},
		{Platform: "darwin", Origin: "http://127.0.0.1:80", Path: "/$(id)"},
		{Platform: "plan9"},
	}
	for _, in := range cases {
		if _, err := a.GetPublishSetupScript(in); err == nil {
			t.Fatalf("expected rejection for %+v", in)
		}
	}
}

func TestPublishSetupScriptWindowsUsesPowerShell(t *testing.T) {
	a := &App{}
	view, err := a.GetPublishSetupScript(PublishSetupInput{Platform: "windows", Hostname: "mcp.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if view.Shell != "PowerShell" || !strings.Contains(view.PasteCommand, "-Hostname 'mcp.example.com'") {
		t.Fatalf("unexpected windows view: %+v", view.Shell)
	}
}
