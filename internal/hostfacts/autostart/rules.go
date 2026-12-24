package autostart

import (
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	critical = storage.SeverityCritical
	high     = storage.SeverityHigh
	medium   = storage.SeverityMedium
	low      = storage.SeverityLow

	certain = hostaudit.ConfidenceHigh
	likely  = hostaudit.ConfidenceMedium
)

// rules has one rule per flag of the collector.
var rules = hostaudit.NewFlagRules(CheckPrefix, Category,
	map[string]string{
		likely: "Confidence: medium. This was read from the text of the command or script, which may do something else than it seems.",
	},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "reverse_shell",
		Title:       "A command that starts by itself opens a shell to another machine",
		Description: "The command connects a shell to a network address (/dev/tcp, nc -e and the like). Attackers use this to come back after a reboot or a login. There is hardly an ordinary use for it.",
		Remediation: "Treat the host as compromised until you know who added this: note the address and the file's time, then remove the entry and look for how it got there.",
	}, Severity: critical, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "writable_by_everyone",
		Title:       "Any user can change what starts by itself",
		Description: "The file can be written by every user, so any of them can run commands as the user it runs as.",
		Remediation: "Remove the write permission with `chmod o-w`, and check that the content is what you expect.",
	}, Severity: high, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "owned_by_other",
		Title:       "Another user owns what starts by itself",
		Description: "The file belongs to a user who is neither root nor the user it runs as. That user can change it, and so run commands as the other one.",
		Remediation: "Set the owner with `chown`, and check that the content is what you expect.",
	}, Severity: high, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "download_and_run",
		Title:       "A command that starts by itself downloads and runs code",
		Description: "The command fetches a file and runs it. Whoever controls that address, or the connection to it, decides what runs here.",
		Remediation: "Find out who added it. If it is wanted, install the program once, from a package or with a checked digest, and start that.",
	}, Severity: high, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "encoded_command",
		Title:       "A command that starts by itself hides what it runs",
		Description: "The command decodes text, such as base64, and runs the result. That is a common way to hide malicious code.",
		Remediation: "Decode the text without running it and find out who added it.",
	}, Severity: high, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "runs_from_temp",
		Title:       "Something starts by itself from a temporary directory",
		Description: "The program is in /tmp, /var/tmp or /dev/shm, where any user can put files. Programs are not installed there; malware often is.",
		Remediation: "Look at the program and find out who added it. If it is wanted, move it to a directory only root can write to.",
	}, Severity: high, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "preload",
		Title:       "A library is loaded into every program that is started",
		Description: "LD_PRELOAD or LD_AUDIT is set, or /etc/ld.so.preload names a library. It can change what programs do and hide files and processes from them. Monitoring and security products use this too.",
		Remediation: "Find out what the library is for and which package it is from. Remove the setting if nobody can tell.",
	}, Severity: high, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "sudo_all_without_password",
		Title:       "sudo gives all of root without a password",
		Description: "A sudoers rule with NOPASSWD allows every command as root. Whoever gets into such an account is root. Cloud images have this for their first user.",
		Remediation: "Remove NOPASSWD, or allow only the commands that are needed. First make sure that the user has a password, or sudo cannot be used any more. Edit the file with `visudo`, and keep a root shell open until sudo works.",
	}, Severity: high, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "sudo_everyone",
		Title:       "sudo allows every user",
		Description: "A sudoers rule is for ALL users, so also for those of services.",
		Remediation: "Name the users or a group instead of ALL, yourself included. Edit the file with `visudo`, and keep a root shell open until sudo works.",
	}, Severity: high, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "writable_by_group",
		Title:       "A group can change what starts by itself",
		Description: "The file can be written by a group that is neither root's nor that of the user it runs as. Its members can run commands as that user.",
		Remediation: "Remove the write permission with `chmod g-w`, or check who is in the group.",
	}, Severity: medium, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "root_runs_from_home",
		Title:       "root runs a program from a user's home",
		Description: "The program is under /home, so the user it belongs to can replace it and become root.",
		Remediation: "Move the program to a directory only root can write to, or run it as that user.",
	}, Severity: medium, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "hidden_path",
		Title:       "Something starts by itself from a hidden directory",
		Description: "The path has a part that starts with a dot and is not one that programs are commonly installed in. A plain directory listing does not show it.",
		Remediation: "Look at the program and find out who added it.",
	}, Severity: medium, Confidence: likely},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "sudo_no_authentication",
		Title:       "sudo does not ask for a password",
		Description: "`Defaults !authenticate` turns the password off for every rule it applies to.",
		Remediation: "Remove the line, and set NOPASSWD only where it is needed. First make sure that the user has a password, or sudo cannot be used any more. Edit the file with `visudo`, and keep a root shell open until sudo works.",
	}, Severity: medium, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "sudo_command_without_password",
		Title:       "sudo allows some commands without a password",
		Description: "Often intended, for scripts. It gives all of root if one of the commands can start another program or write a file, as editors, pagers, package managers and tar can.",
		Remediation: "Check that the commands cannot do more than intended, and that only root can write to them.",
	}, Severity: low, Confidence: certain},
	hostaudit.FlagRule{Rule: hostaudit.Rule{
		ID:          "sudo_negated_command",
		Title:       "sudo forbids single commands",
		Description: "A rule such as `ALL, !/bin/sh` does not hold: a copy of the program under another name is allowed.",
		Remediation: "List the commands that are allowed instead. Edit the file with `visudo`, and keep a root shell open until sudo works.",
	}, Severity: low, Confidence: certain},
)

// Flags lists the rules that a flag of the collector names.
func Flags() []string { return rules.Flags() }
