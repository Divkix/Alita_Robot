package main

import (
	"cmp"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/divkix/Alita_Robot/alita/utils/helpers"
)

// module is one registered module and the commands it registered.
type module struct {
	Name      string // registered name, such as "AntiRaid"
	HelpNames []string
	Commands  []command
}

// command is one descriptor: its name, aliases and what the docs say about it.
type command struct {
	helpers.CommandEntry
	Description string
	Examples    []string
}

// localeText is the en.yml and config.yml text the docs use.
type localeText struct {
	en     map[string]any
	config map[string]any
}

func readLocales(dir string) (localeText, error) {
	var text localeText
	for name, target := range map[string]*map[string]any{"en.yml": &text.en, "config.yml": &text.config} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return text, err
		}
		if err := yaml.Unmarshal(raw, target); err != nil {
			return text, fmt.Errorf("parse %s: %w", name, err)
		}
	}
	return text, nil
}

func (t localeText) enString(key string) string {
	s, _ := t.en[key].(string)
	return s
}

// helpNames returns config.yml alt_names for the module: the names /help
// also finds it by.
func (t localeText) helpNames(module string) []string {
	altNames, _ := t.config["alt_names"].(map[string]any)
	list, _ := altNames[module].([]any)
	names := make([]string, 0, len(list))
	for _, name := range list {
		if s, ok := name.(string); ok {
			names = append(names, s)
		}
	}
	return names
}

// localeKey is the module's locale prefix: its lowercase name, or that with an
// "s" when only the plural has help text (Dev → devs).
func (t localeText) localeKey(module string) string {
	key := strings.ToLower(module)
	if t.enString(key+"_help_msg") == "" && t.enString(key+"s_help_msg") != "" {
		return key + "s"
	}
	return key
}

// extendLines returns the commands of en.yml <key>_extend_msg in order, with
// their descriptions, as the /commands menu reads them.
func (t localeText) extendLines(key string) (order []string, descriptions map[string]string) {
	descriptions = map[string]string{}
	for line := range strings.SplitSeq(t.enString(key+"_extend_msg"), "\n") {
		name, desc, found := strings.Cut(strings.TrimSpace(line), " — ")
		if !found || !strings.HasPrefix(name, "/") {
			continue
		}
		cmd := strings.TrimPrefix(name, "/")
		if _, seen := descriptions[cmd]; !seen {
			order = append(order, cmd)
		}
		descriptions[cmd] = cleanText(desc)
	}
	return order, descriptions
}

// helpLineRe matches a <module>_help_msg command line: "× /cmd <args>: text".
var helpLineRe = regexp.MustCompile(`^(?:×|-|•)?\s*/([a-z0-9_]+)\b[^:]*:\s+(.+)$`)

// helpDescription is the command's text in en.yml <key>_help_msg, for
// commands the /commands menu does not list.
func (t localeText) helpDescription(key, cmd string) string {
	for line := range strings.SplitSeq(t.enString(key+"_help_msg"), "\n") {
		if m := helpLineRe.FindStringSubmatch(strings.TrimSpace(line)); m != nil && m[1] == cmd {
			return cleanText(m[2])
		}
	}
	return ""
}

// tagRe matches the tags of Telegram's HTML; placeholders such as <module>
// stay text.
var tagRe = regexp.MustCompile(`</?(?:b|strong|i|em|u|ins|s|strike|del|a|code|pre|blockquote|tg-spoiler)\b[^>]*>`)

// cleanText turns Telegram HTML into plain Markdown text: <code> becomes
// backticks, other tags go, entities are decoded.
func cleanText(s string) string {
	s = strings.NewReplacer("<code>", "`", "</code>", "`").Replace(s)
	s = html.UnescapeString(tagRe.ReplaceAllString(s, ""))
	return strings.TrimSpace(s)
}

// buildModules groups the manifest's spellings into descriptors per module.
// Commands keep the order of the module's /commands menu list; the rest
// follow alphabetically.
func buildModules(manifest map[string]helpers.CommandEntry, text localeText) []module {
	byModule := map[string]map[string]helpers.CommandEntry{}
	for _, entry := range manifest {
		if byModule[entry.Module] == nil {
			byModule[entry.Module] = map[string]helpers.CommandEntry{}
		}
		byModule[entry.Module][entry.Name] = entry
	}

	out := make([]module, 0, len(byModule))
	for name, entries := range byModule {
		key := text.localeKey(name)
		order, extend := text.extendLines(key)
		rank := func(cmd string) int {
			if i := slices.Index(order, cmd); i >= 0 {
				return i
			}
			return len(order)
		}
		m := module{Name: name, HelpNames: text.helpNames(name)}
		for _, entry := range entries {
			cmd := command{CommandEntry: entry}
			spellings := append([]string{entry.Name}, entry.Aliases...)
			for _, spelling := range spellings {
				// An alias's menu line points at another spelling of the
				// same command, which the row already lists.
				other, isAlias := strings.CutPrefix(extend[spelling], "same as /")
				sameRow := isAlias && slices.Contains(spellings, other)
				if cmd.Description == "" && !sameRow {
					cmd.Description = extend[spelling]
				}
				if example, _ := text.config[spelling+"_example"].(string); example != "" {
					cmd.Examples = append(cmd.Examples, example)
				}
			}
			if cmd.Description == "" {
				cmd.Description = text.helpDescription(key, entry.Name)
			}
			m.Commands = append(m.Commands, cmd)
		}
		slices.SortFunc(m.Commands, func(a, b command) int {
			return cmp.Or(cmp.Compare(rank(a.Name), rank(b.Name)), cmp.Compare(a.Name, b.Name))
		})
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b module) int { return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

// whoCanUse names who can run the command: an audience a check names, else
// "Everyone" when some form works for a member, else the admins with the
// rights the checks need.
func whoCanUse(entry helpers.CommandEntry) string {
	var who, rights []string
	for _, check := range entry.Checks {
		if check.Who != "" && !slices.Contains(who, check.Who) {
			who = append(who, check.Who)
		}
		if check.UserRight != "" && !slices.Contains(rights, check.UserRight) {
			rights = append(rights, check.UserRight)
		}
	}
	switch {
	case len(who) > 0:
		return strings.Join(who, "; ")
	case !entry.AdminOnly:
		return "Everyone"
	case len(rights) > 0:
		return "Admins with " + strings.Join(rights, " and ")
	default:
		return "Admins"
	}
}

// botNeeds names the admin rights the bot needs, or "Admin" when it only
// needs to be an admin.
func botNeeds(entry helpers.CommandEntry) string {
	var rights []string
	admin := false
	for _, check := range entry.Checks {
		switch {
		case check.BotRight == helpers.BotAdminRight:
			admin = true
		case check.BotRight != "" && !slices.Contains(rights, check.BotRight):
			rights = append(rights, check.BotRight)
		}
	}
	switch {
	case len(rights) > 0:
		return strings.Join(rights, ", ")
	case admin:
		return helpers.BotAdminRight
	default:
		return "—"
	}
}

func yesNo(b bool) string {
	if b {
		return "✅"
	}
	return "❌"
}

// cell escapes text for a Markdown table cell: pipes everywhere, and angle
// brackets outside code spans, where Markdown would take <module> for HTML.
func cell(s string) string {
	if s == "" {
		return "—"
	}
	parts := strings.Split(s, "`")
	for i := 0; i < len(parts); i += 2 {
		parts[i] = strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(parts[i])
	}
	return strings.ReplaceAll(strings.Join(parts, "`"), "|", `\|`)
}

func commandTable(b *strings.Builder, commands []command) {
	b.WriteString("| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |\n")
	b.WriteString("|---|---|---|---|---|---|\n")
	for _, cmd := range commands {
		names := "`/" + cmd.Name + "`"
		for _, alias := range cmd.Aliases {
			names += ", `/" + alias + "`"
		}
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s | %s |\n", names, cell(cmd.Description),
			cell(whoCanUse(cmd.CommandEntry)), cell(botNeeds(cmd.CommandEntry)),
			yesNo(cmd.PMGroupArg != helpers.PMGroupArgOff), yesNo(cmd.Disableable))
	}
}

const tableNotes = "**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. " +
	"**Disableable**: admins can turn the command off for members with `/disable`.\n"

// renderModule is a module page's generated block.
func renderModule(m module) string {
	var b strings.Builder
	b.WriteString("## Commands\n\n")
	commandTable(&b, m.Commands)
	b.WriteString("\n" + tableNotes)
	var examples []string
	for _, cmd := range m.Commands {
		examples = append(examples, cmd.Examples...)
	}
	if len(examples) > 0 {
		b.WriteString("\n### Examples\n\n```text\n" + strings.Join(examples, "\n") + "\n```\n")
	}
	if len(m.HelpNames) > 0 {
		b.WriteString("\n`/help` also finds this module as: `" + strings.Join(m.HelpNames, "`, `") + "`.\n")
	}
	return b.String()
}

// renderReference is the full command reference: every module's table,
// linked to its page.
func renderReference(mods []module, pageURL map[string]string) string {
	var b strings.Builder
	descriptors, spellings := 0, 0
	for _, m := range mods {
		descriptors += len(m.Commands)
		for _, cmd := range m.Commands {
			spellings += 1 + len(cmd.Aliases)
		}
	}
	fmt.Fprintf(&b, "%d commands (%d names with aliases) in %d modules.\n\n%s", descriptors, spellings, len(mods), tableNotes)
	for _, m := range mods {
		fmt.Fprintf(&b, "\n## [%s](%s)\n\n", m.Name, pageURL[m.Name])
		commandTable(&b, m.Commands)
	}
	return b.String()
}
