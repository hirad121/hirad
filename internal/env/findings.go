package env

import "fmt"

// findings turns the facts into advice. Rule ids are stable; the order is fixed.
func findings(r Report) []Finding {
	out := []Finding{}
	add := func(rule, sev, msg, hint string) {
		out = append(out, Finding{Rule: rule, Severity: sev, Message: msg, Hint: hint})
	}

	if r.Privileges.Elevated != nil && *r.Privileges.Elevated {
		who, sev := "administrator", SeverityReview
		if r.OS.Name != "windows" {
			who = "root"
		}
		if r.OS.Container != nil && *r.OS.Container {
			sev = SeverityInfo // root is normal inside a container
		}
		add("shell_elevated", sev, "hirad is running as "+who,
			"Use a normal user shell for development; elevate only for the one step that needs it.")
	}
	if r.OS.WSL != nil && *r.OS.WSL {
		add("inside_wsl", SeverityInfo, "Running inside WSL: Linux tools on a Windows machine",
			"Windows files appear under /mnt/c; keep one copy of a repo, not one per side.")
	}
	if r.OS.Translated != nil && *r.OS.Translated {
		add("emulated_binary", SeverityReview,
			fmt.Sprintf("This %s build of hirad runs emulated on an %s machine", r.OS.ArchBinary, r.OS.ArchMachine),
			"Use the native build when one is available; emulation can change what tools report.")
	}
	if r.OS.Name == "windows" && r.Shell.Kind == "powershell" {
		add("powershell_5_1", SeverityInfo, "Windows PowerShell 5.1: '>' writes UTF-16 and quoting differs from newer shells",
			"Use Out-File -Encoding utf8 for files, double-check quotes in arguments, or use PowerShell 7 (pwsh).")
	}
	out = append(out, toolFindings(r)...)
	out = append(out, repoFindings(r)...)
	if r.Console.UTF8 != nil && !*r.Console.UTF8 {
		hint := "Set LANG or LC_ALL to a UTF-8 locale (for example C.UTF-8) if non-ASCII text looks garbled; hirad's own text output stays ASCII."
		if r.OS.Name == "windows" {
			hint = "Run 'chcp 65001' in this console if non-ASCII text looks garbled; hirad's own text output stays ASCII."
		}
		add("console_not_utf8", SeverityInfo, "Console encoding is "+r.Console.Encoding+", not UTF-8", hint)
	}
	return out
}
