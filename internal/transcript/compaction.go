// Compactions: the records Claude writes when it compacts a conversation, folded into one
// KindCompaction message so a history shows "Conversation compacted" once instead of a page of
// summary, a /compact command and its output.
//
// Read against Claude Code 2.1.x transcripts (manual and automatic):
//
//	system compact_boundary (compactMetadata: trigger, preTokens, postTokens)
//	user isCompactSummary   "This session is being continued from a previous conversation …"
//	user isMeta             <local-command-caveat> (already skipped as isMeta)
//	user                    <command-name>/compact</command-name> …       (manual only)
//	user                    <local-command-stdout>Compacted …</local-command-stdout> (manual only)
//	attachment …            re-sent context and SessionStart hook output (never shown)
//
// A /compact typed while Claude was busy is queued, and the transcript then also has the bare
// prompt "/compact <args>" just before the boundary. A /compact that fails writes the command,
// then a system local_command record with the error on stderr, and no boundary. Detection goes by the records' own fields (the boundary's subtype,
// isCompactSummary) and Claude's own command wrapper at the start of a record, never by text a
// human could have pasted: the command and output records are folded only while a compaction is
// open, and a compaction stays open only until something else is said.

package transcript

import (
	"encoding/json"
	"strings"
)

// system handles a system record: a compaction boundary opens a compaction; a local command's
// output (a failed /compact's error) is folded into an open one. Anything else yields nothing.
func (n *Normaliser) system(rec record) []Message {
	switch rec.Subtype {
	case "compact_boundary":
		msg := n.openCompaction(rec.UUID, rec)
		if meta := rec.CompactMetadata; meta != nil {
			msg.Compaction.Trigger, msg.Compaction.PreTokens, msg.Compaction.PostTokens = meta.Trigger, meta.PreTokens, meta.PostTokens
		}
		if msg.Compaction.Trigger == "" {
			msg.Compaction.Trigger = "auto"
		}
		return []Message{msg.clone()}
	case "local_command":
		var text string
		if n.compaction == nil || json.Unmarshal(rec.Content, &text) != nil {
			return nil
		}
		if output, ok := commandOutputText(text); ok {
			return []Message{n.addOutput(output)}
		}
	}
	return nil
}

// openCompaction returns the compaction a boundary belongs to: the open one when it is still
// only a /compact command waiting for its boundary (no output yet: a failed one has its error),
// otherwise a new one with the given id.
func (n *Normaliser) openCompaction(id string, rec record) *Message {
	n.lastText = nil
	if c := n.compaction; c != nil && c.Compaction.Trigger == "" && c.Compaction.Summary == "" && c.Compaction.Output == "" {
		return c
	}
	n.compaction = &Message{ID: id, Kind: KindCompaction, Compaction: &Compaction{}, At: rec.Timestamp}
	return n.compaction
}

// compactSummary folds the continuation summary into the open compaction, or starts one when the
// transcript was picked up after its boundary.
func (n *Normaliser) compactSummary(rec record) []Message {
	summary := strings.TrimSpace(messageText(rec.Message.Content))
	if summary == "" {
		return nil
	}
	msg := n.compaction
	if msg == nil || msg.Compaction.Summary != "" {
		msg = n.openCompaction(rec.UUID, rec)
		msg.Compaction.Trigger = "auto"
	}
	msg.Compaction.Summary = truncateText(summary, maxTextBytes)
	return []Message{msg.clone()}
}

// compactCommand recognises a /compact command record, wrapped by Claude or the bare queued
// prompt (it opens a compaction when none is open, or the open one has finished: one that will
// fail, or the prompt written before its boundary), and, while a compaction is open, the
// command's local output. ok is false for anything else.
func (n *Normaliser) compactCommand(rec record, text string) (Message, bool) {
	text = strings.TrimSpace(text)
	if line, ok := compactLine(text); ok {
		msg := n.compaction
		if msg == nil || msg.Compaction.Output != "" {
			n.compaction = &Message{ID: rec.UUID, Kind: KindCompaction, Compaction: &Compaction{}, At: rec.Timestamp}
			msg = n.compaction
		}
		msg.Compaction.Command = truncateText(line, maxTextBytes)
		return msg.clone(), true
	}
	if n.compaction == nil {
		return Message{}, false
	}
	if output, ok := commandOutputText(text); ok {
		return n.addOutput(output), true
	}
	return Message{}, false
}

// compactLine is the "/compact <args>" a record holds when it is Claude's command wrapper for
// /compact, or the bare prompt typed in Claude Code (which runs it as the command).
func compactLine(text string) (string, bool) {
	if strings.HasPrefix(text, "<command-") {
		name := commandName.FindStringSubmatch(text)
		if name == nil || strings.TrimSpace(name[1]) != "/compact" {
			return "", false
		}
		line := "/compact"
		if args := commandArgs.FindStringSubmatch(text); args != nil && strings.TrimSpace(args[1]) != "" {
			line += " " + strings.TrimSpace(args[1])
		}
		return line, true
	}
	if fields := strings.Fields(text); len(fields) > 0 && fields[0] == "/compact" {
		return text, true
	}
	return "", false
}

// addOutput appends a line of command output to the open compaction.
func (n *Normaliser) addOutput(output string) Message {
	c := n.compaction.Compaction
	if output != "" {
		if c.Output != "" {
			c.Output += "\n"
		}
		c.Output = truncateText(c.Output+output, maxTextBytes)
	}
	return n.compaction.clone()
}

// endCompaction closes the open compaction once anything else has been said.
func (n *Normaliser) endCompaction(messages []Message) {
	for _, msg := range messages {
		if msg.Kind != KindCompaction {
			n.compaction = nil
			return
		}
	}
}

// commandOutputText is the text inside a record that is wholly a local command's stdout or stderr,
// ANSI removed.
func commandOutputText(text string) (string, bool) {
	match := commandOutput.FindStringSubmatch(strings.TrimSpace(text))
	if match == nil {
		return "", false
	}
	return strings.TrimSpace(stripANSI(match[1])), true
}

// messageText is a message's content as text: a string, or its text blocks joined.
func messageText(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var blocks []block
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	parts := []string{}
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}
