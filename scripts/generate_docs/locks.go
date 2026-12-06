package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// LockType represents a lock type that can be enabled/disabled
type LockType struct {
	Name        string
	Description string
	Category    string // "permission" or "restriction"
}

// parseLockTypes extracts lock types from locks.go by parsing the lockMap and restrMap
func parseLockTypes(locksPath string) ([]LockType, error) {
	data, err := os.ReadFile(filepath.Clean(locksPath))
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", locksPath, err)
	}

	content := string(data)
	var lockTypes []LockType

	// Regex patterns to extract map keys
	// Matches: "key": value,
	mapEntryPattern := regexp.MustCompile(`"(\w+)":\s*[^,}]+,?`)

	// Find lockMap section
	lockMapStart := strings.Index(content, "lockMap = map[string]filters.Message{")
	lockMapEnd := -1
	if lockMapStart != -1 {
		depth := 0
		for i := lockMapStart; i < len(content); i++ {
			if content[i] == '{' {
				depth++
			} else if content[i] == '}' {
				depth--
				if depth == 0 {
					lockMapEnd = i
					break
				}
			}
		}
	}

	// Extract permission locks from lockMap
	if lockMapStart != -1 && lockMapEnd != -1 {
		lockMapSection := content[lockMapStart:lockMapEnd]
		matches := mapEntryPattern.FindAllStringSubmatch(lockMapSection, -1)
		for _, match := range matches {
			if len(match) >= 2 {
				lockName := match[1]
				description := getLockDescription(lockName, "permission")
				lockTypes = append(lockTypes, LockType{
					Name:        lockName,
					Description: description,
					Category:    "permission",
				})
			}
		}
	}

	// Find restrMap section
	restrMapStart := strings.Index(content, "restrMap = map[string]filters.Message{")
	restrMapEnd := -1
	if restrMapStart != -1 {
		depth := 0
		for i := restrMapStart; i < len(content); i++ {
			if content[i] == '{' {
				depth++
			} else if content[i] == '}' {
				depth--
				if depth == 0 {
					restrMapEnd = i
					break
				}
			}
		}
	}

	// Extract restriction locks from restrMap
	if restrMapStart != -1 && restrMapEnd != -1 {
		restrMapSection := content[restrMapStart:restrMapEnd]
		matches := mapEntryPattern.FindAllStringSubmatch(restrMapSection, -1)
		for _, match := range matches {
			if len(match) >= 2 {
				lockName := match[1]
				description := getLockDescription(lockName, "restriction")
				lockTypes = append(lockTypes, LockType{
					Name:        lockName,
					Description: description,
					Category:    "restriction",
				})
			}
		}
	}

	// Sort lock types: restrictions first, then permissions, alphabetically within each category
	sort.Slice(lockTypes, func(i, j int) bool {
		if lockTypes[i].Category != lockTypes[j].Category {
			return lockTypes[i].Category == "restriction" // Restrictions come first
		}
		return lockTypes[i].Name < lockTypes[j].Name
	})

	return lockTypes, nil
}

// getLockDescription returns a human-readable description for a lock type
func getLockDescription(lockName, category string) string {
	// Descriptions based on the lock implementation in locks.go
	descriptions := map[string]string{
		// Permission locks (from lockMap)
		"sticker":     "Blocks sticker messages",
		"audio":       "Blocks audio file messages",
		"voice":       "Blocks voice messages",
		"document":    "Blocks document files (excludes GIFs/animations)",
		"video":       "Blocks video messages",
		"videonote":   "Blocks video note messages (round videos)",
		"contact":     "Blocks contact card messages",
		"photo":       "Blocks photo messages",
		"gif":         "Blocks GIF/animation messages",
		"url":         "Blocks messages containing URLs",
		"bots":        "Prevents users who are neither admins nor approved from adding bots to the group",
		"forward":     "Blocks forwarded messages",
		"game":        "Blocks game messages",
		"location":    "Blocks location/venue messages",
		"rtl":         "Blocks message text and media captions containing Arabic-script characters (U+0600-U+06FF); other RTL scripts such as Hebrew are not checked",
		"anonchannel": "Blocks messages from anonymous channels and linked channel posts",

		// Restriction locks (from restrMap)
		"messages": "Blocks all text, media, contacts, locations, games, stickers, and GIFs",
		"comments": "Blocks messages from non-members (discussion comments)",
		"media":    "Blocks all media files (audio, document, GIF, video, photo, video note, voice)",
		"other":    "Blocks games, stickers, and GIFs",
		"previews": "Blocks messages containing URLs, whether or not a preview is shown (same match as url)",
		"all":      "Blocks all messages from users who are neither admins nor approved",
	}

	if desc, exists := descriptions[lockName]; exists {
		return desc
	}

	return "No description available"
}

// renderLockTypes renders api-reference/lock-types.md, which is generated whole.
func renderLockTypes(lockTypes []LockType) string {
	var content strings.Builder

	// Frontmatter
	content.WriteString("---\n")
	content.WriteString("title: Lock Types\n")
	content.WriteString("description: Complete reference of all available lock types in the Locks module\n")
	content.WriteString("---\n\n")

	// Overview
	content.WriteString("# 🔒 Lock Types Reference\n\n")
	content.WriteString("This page documents all available lock types in the Locks module. ")
	content.WriteString("Locks allow administrators to restrict specific types of content or actions in their groups.\n\n")

	// Count lock types by category
	permissionCount := 0
	restrictionCount := 0
	for _, lock := range lockTypes {
		switch lock.Category {
		case "permission":
			permissionCount++
		case "restriction":
			restrictionCount++
		}
	}

	content.WriteString("## Overview\n\n")
	fmt.Fprintf(&content, "- **Total Lock Types**: %d\n", len(lockTypes))
	fmt.Fprintf(&content, "- **Permission Locks**: %d (specific content types)\n", permissionCount)
	fmt.Fprintf(&content, "- **Restriction Locks**: %d (broad categories)\n", restrictionCount)
	content.WriteString("\n")

	// How locks work
	content.WriteString("## How Locks Work\n\n")
	content.WriteString("Locks prevent users who are neither admins nor approved from posting specific types of content. ")
	content.WriteString("When a lock is enabled, the bot will automatically delete matching messages from regular users.\n\n")

	content.WriteString("### Usage\n\n")
	content.WriteString("```\n")
	content.WriteString("/lock <lock_type> [lock_type2 ...]\n")
	content.WriteString("/unlock <lock_type> [lock_type2 ...]\n")
	content.WriteString("/locks - View the lock settings stored for this chat\n")
	content.WriteString("/locktypes - View all available lock types\n")
	content.WriteString("```\n\n")

	// Restriction Locks
	content.WriteString("## Restriction Locks\n\n")
	content.WriteString("Restriction locks affect broad categories of messages. ")
	content.WriteString("These are powerful locks that can block multiple content types at once.\n\n")

	content.WriteString("| Lock Type | Description |\n")
	content.WriteString("|-----------|-------------|\n")

	for _, lock := range lockTypes {
		if lock.Category == "restriction" {
			fmt.Fprintf(&content, "| `%s` | %s |\n", lock.Name, lock.Description)
		}
	}
	content.WriteString("\n")

	// Permission Locks
	content.WriteString("## Permission Locks\n\n")
	content.WriteString("Permission locks target specific types of content or actions. ")
	content.WriteString("Use these for fine-grained control over what users can post.\n\n")

	content.WriteString("| Lock Type | Description |\n")
	content.WriteString("|-----------|-------------|\n")

	for _, lock := range lockTypes {
		if lock.Category == "permission" {
			fmt.Fprintf(&content, "| `%s` | %s |\n", lock.Name, lock.Description)
		}
	}
	content.WriteString("\n")

	// Media types section
	content.WriteString("## Media Type Locks\n\n")
	content.WriteString("These locks control specific types of media content:\n\n")
	mediaTypes := []string{"photo", "video", "audio", "voice", "document", "gif", "sticker", "videonote"}
	for _, mediaType := range mediaTypes {
		for _, lock := range lockTypes {
			if lock.Name == mediaType && lock.Category == "permission" {
				fmt.Fprintf(&content, "- **`%s`**: %s\n", lock.Name, lock.Description)
			}
		}
	}
	content.WriteString("\n")

	// Content behavior locks
	content.WriteString("## Content Behavior Locks\n\n")
	content.WriteString("These locks control how content behaves:\n\n")
	behaviorTypes := []string{"forward", "url", "previews", "rtl", "anonchannel", "comments"}
	for _, behaviorType := range behaviorTypes {
		for _, lock := range lockTypes {
			if lock.Name == behaviorType {
				fmt.Fprintf(&content, "- **`%s`**: %s\n", lock.Name, lock.Description)
			}
		}
	}
	content.WriteString("\n")

	// Special locks
	content.WriteString("## Special Locks\n\n")

	content.WriteString("### `bots`\n\n")
	for _, lock := range lockTypes {
		if lock.Name == "bots" {
			fmt.Fprintf(&content, "%s\n\n", lock.Description)
		}
	}
	content.WriteString("**Behavior**: When enabled, the bot will automatically ban any bot added by a user who is neither an admin nor approved.\n\n")

	content.WriteString("### `all`\n\n")
	for _, lock := range lockTypes {
		if lock.Name == "all" {
			fmt.Fprintf(&content, "%s\n\n", lock.Description)
		}
	}
	content.WriteString("**Use Case**: Useful for temporarily freezing chat activity or creating read-only channels.\n\n")

	// Examples
	content.WriteString("## Examples\n\n")

	content.WriteString("### Prevent Media Spam\n\n")
	content.WriteString("```\n")
	content.WriteString("/lock media\n")
	content.WriteString("```\n")
	content.WriteString("Blocks all media files (audio, documents, GIFs, videos, photos, video notes, and voice messages).\n\n")

	content.WriteString("### Create Read-Only Chat\n\n")
	content.WriteString("```\n")
	content.WriteString("/lock all\n")
	content.WriteString("```\n")
	content.WriteString("Prevents all users who are neither admins nor approved from sending any messages.\n\n")

	content.WriteString("### Block Forwarded Content\n\n")
	content.WriteString("```\n")
	content.WriteString("/lock forward\n")
	content.WriteString("```\n")
	content.WriteString("Prevents users from forwarding messages from other chats.\n\n")

	content.WriteString("### Prevent Bot Addition\n\n")
	content.WriteString("```\n")
	content.WriteString("/lock bots\n")
	content.WriteString("```\n")
	content.WriteString("Only admins and approved users can add bots to the group.\n\n")

	content.WriteString("### Multiple Locks at Once\n\n")
	content.WriteString("```\n")
	content.WriteString("/lock sticker gif video\n")
	content.WriteString("```\n")
	content.WriteString("Lock multiple content types in a single command.\n\n")

	// Admin exemption
	content.WriteString("## Important Notes\n\n")
	content.WriteString("### Admin and Approved User Exemption\n\n")
	content.WriteString("All locks automatically exempt administrators and approved users (see /approve). They can always post any content type, ")
	content.WriteString("regardless of which locks are enabled.\n\n")

	content.WriteString("### Bot Permissions\n\n")
	content.WriteString("The bot requires the following permissions to enforce locks:\n\n")
	content.WriteString("- **Delete Messages**: Required to remove locked content\n")
	content.WriteString("- **Ban Users**: Only for the `bots` lock (to ban unauthorized bot additions)\n\n")

	content.WriteString("### Interaction with Other Modules\n\n")
	content.WriteString("Locks work independently but complement other moderation modules:\n\n")
	content.WriteString("- **Antiflood**: Locks control content types, antiflood controls message frequency\n")
	content.WriteString("- **Filters**: Custom filters can block specific words/patterns, locks block content types\n")
	content.WriteString("- **Blacklist**: Blacklist blocks specific words, locks block entire categories\n\n")

	// Related commands
	content.WriteString("## Related Commands\n\n")
	content.WriteString("- `/lock <type>` - Enable one or more locks\n")
	content.WriteString("- `/unlock <type>` - Disable one or more locks\n")
	content.WriteString("- `/locks` - View the lock settings stored for this chat (true = locked, false = unlocked)\n")
	content.WriteString("- `/locktypes` - View all available lock types\n\n")

	content.WriteString("For more information, see the [Locks module documentation](/commands/locks/).\n\n")
	return content.String()
}
