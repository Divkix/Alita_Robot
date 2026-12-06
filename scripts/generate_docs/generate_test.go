package main

import (
	"strings"
	"testing"

	"github.com/divkix/Alita_Robot/alita/utils/helpers"
)

func testModules() []module {
	return []module{
		{Name: "Bans", Commands: []command{{
			CommandEntry: helpers.CommandEntry{Module: "Bans", Name: "ban", AdminOnly: true},
			Description:  "ban a user",
		}}},
		{Name: "Notes", Commands: []command{{
			CommandEntry: helpers.CommandEntry{Module: "Notes", Name: "save", Aliases: []string{"addnote"}, AdminOnly: true},
			Description:  "save a note",
		}}},
	}
}

func TestRenderPagesRewritesOnlyTheBlocks(t *testing.T) {
	const (
		bansOpen  = "<!-- generated:commands Bans (make generate-docs writes this block) -->"
		notesOpen = "<!-- generated:commands Notes -->"
	)
	pages := map[string]string{
		"commands/moderation/index.md": "# Moderation\n\nintro | kept\n\n" +
			bansOpen + "\nstale bans\n" + blockEnd + "\n\nbetween the blocks\n\n" +
			notesOpen + "\nstale notes\n" + blockEnd + "\n\n## Outro\nkept\n",
		"api-reference/commands.md": "Reference\n\n<!-- generated:commands all -->\n" + blockEnd + "\n",
	}

	out, err := renderPages(pages, testModules())
	if err != nil {
		t.Fatal(err)
	}

	page := out["commands/moderation/index.md"]
	for _, kept := range []string{
		"# Moderation\n\nintro | kept\n\n" + bansOpen + "\n\n",
		"\n" + blockEnd + "\n\nbetween the blocks\n\n" + notesOpen + "\n\n",
		"\n" + blockEnd + "\n\n## Outro\nkept\n",
	} {
		if !strings.Contains(page, kept) {
			t.Errorf("page lost the text around its blocks %q:\n%s", kept, page)
		}
	}
	if strings.Contains(page, "stale") {
		t.Errorf("page kept a block's old content:\n%s", page)
	}
	bans, notes, _ := strings.Cut(page, "between the blocks")
	if !strings.Contains(bans, "`/ban`") || strings.Contains(bans, "`/save`") {
		t.Errorf("the Bans block does not hold exactly the Bans table:\n%s", bans)
	}
	if !strings.Contains(notes, "`/save`, `/addnote`") || strings.Contains(notes, "`/ban`") {
		t.Errorf("the Notes block does not hold exactly the Notes table:\n%s", notes)
	}

	reference := out["api-reference/commands.md"]
	for _, want := range []string{"## [Bans](/commands/moderation/)", "## [Notes](/commands/moderation/)", "`/ban`", "`/save`"} {
		if !strings.Contains(reference, want) {
			t.Errorf("reference lacks %q:\n%s", want, reference)
		}
	}
}

func TestRenderPagesRejectsBadBlocks(t *testing.T) {
	block := func(name string) string {
		return "<!-- generated:commands " + name + " -->\n" + blockEnd + "\n"
	}
	cases := []struct {
		name  string
		pages map[string]string
		want  string // the module or page the error must name
	}{
		{"module without a block", map[string]string{"a.md": block("Bans")}, "Notes"},
		{"two blocks for a module", map[string]string{"a.md": block("Bans") + block("Notes"), "b.md": block("Bans")}, "b.md"},
		{"block naming no module", map[string]string{"a.md": block("Bans") + block("Notes") + block("Bogus")}, "Bogus"},
		// The unclosed Bans block must not swallow the Notes block after it.
		{"unclosed block", map[string]string{"a.md": "<!-- generated:commands Bans -->\ntext\n" + block("Notes")}, "not closed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := renderPages(tc.pages, testModules())
			if err == nil {
				t.Fatalf("renderPages accepted the pages and wrote %v", out)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not name %q", err, tc.want)
			}
		})
	}
}

func TestPermissionColumns(t *testing.T) {
	cases := []struct {
		name          string
		entry         helpers.CommandEntry
		who, botNeeds string
	}{
		{
			"a named audience wins over the rights",
			helpers.CommandEntry{AdminOnly: true, Checks: []helpers.CheckDoc{
				{UserRight: "Ban Users", BotRight: helpers.BotAdminRight}, {Who: "Group owner"},
			}},
			"Group owner", "Admin",
		},
		{
			"a named audience a member can pass is not Everyone",
			helpers.CommandEntry{Checks: []helpers.CheckDoc{{Kind: helpers.CheckKindMember, Who: "Federation owner"}}},
			"Federation owner", "—",
		},
		{
			"a member command needs no admin, whatever the bot needs",
			helpers.CommandEntry{Checks: []helpers.CheckDoc{{BotRight: "Ban Users"}}},
			"Everyone", "Ban Users",
		},
		{
			"rights are listed once each, and named bot rights replace plain Admin",
			helpers.CommandEntry{AdminOnly: true, Checks: []helpers.CheckDoc{
				{UserRight: "Ban Users", BotRight: helpers.BotAdminRight},
				{UserRight: "Delete Messages", BotRight: "Delete Messages"},
				{UserRight: "Ban Users", BotRight: "Ban Users"},
			}},
			"Admins with Ban Users and Delete Messages", "Delete Messages, Ban Users",
		},
		{
			"an admin check without a right",
			helpers.CommandEntry{AdminOnly: true, Checks: []helpers.CheckDoc{{Kind: helpers.CheckKindAdmin}}},
			"Admins", "—",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := whoCanUse(tc.entry); got != tc.who {
				t.Errorf("whoCanUse = %q, want %q", got, tc.who)
			}
			if got := botNeeds(tc.entry); got != tc.botNeeds {
				t.Errorf("botNeeds = %q, want %q", got, tc.botNeeds)
			}
		})
	}
}
