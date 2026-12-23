//go:build windows

package notification

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestToastCommandKeepsContentOutOfTheScript(t *testing.T) {
	quotes := map[string]string{
		"apostrophe":                   "'",
		"left quotation mark":          "\u2018",
		"right quotation mark":         "\u2019",
		"low quotation mark":           "\u201A",
		"high-reversed quotation mark": "\u201B",
	}

	for name, quote := range quotes {
		t.Run(name, func(t *testing.T) {
			payload := quote + "); Start-Process calc; #"
			toastXML := "<toast>" + payload + "</toast>"

			cmd := toastCommand(context.Background(), toastXML)

			if script := strings.Join(cmd.Args, " "); strings.Contains(script, "Start-Process") {
				t.Errorf("notification content became part of the script: %s", script)
			}
			if !slices.Contains(cmd.Env, toastXMLEnv+"="+toastXML) {
				t.Error("toast XML is not passed through the environment")
			}
		})
	}
}
