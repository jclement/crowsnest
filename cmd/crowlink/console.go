package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/term"
)

type event struct {
	at, detail         string
	kind, status, text string
	rule               scope
}
type menu struct {
	title    string
	labels   []string
	selected int
	target   scope
	answer   chan string
}
type console struct {
	mu                    sync.Mutex
	origin, state, notice string
	rows                  []event
	rules                 *ruleBook
	selected              int
	reviewing             bool
	menu                  *menu
	tty                   *os.File
	restore               func()
	closed                bool
}

func startConsole(ctx context.Context, cancel context.CancelFunc, origin string, rules *ruleBook) *console {
	if !term.IsTerminal(int(os.Stdout.Fd())) || os.Getenv("TERM") == "dumb" {
		return nil
	}
	tty, reset, err := openConsole()
	if err != nil {
		return nil
	}
	c := &console{tty: tty, restore: reset, origin: origin, rules: rules, state: "connecting"}
	if rules.loadErr != nil {
		c.notice = "Could not load local rules. Stored approvals are disabled."
	}
	fmt.Print("\033[?1049h\033[?25l")
	c.draw()
	go func() {
		var buf [64]byte
		var esc bool
		for ctx.Err() == nil {
			n, err := tty.Read(buf[:])
			if err != nil {
				cancel()
				return
			}
			for _, key := range buf[:n] {
				if key == 27 {
					esc = true
					continue
				}
				if esc {
					if key == '[' || key == 'O' {
						continue
					}
					esc = false
					switch key {
					case 'A':
						key = 'k'
					case 'B':
						key = 'j'
					default:
						continue
					}
				}
				if key == 3 || key == 'q' {
					cancel()
					return
				}
				c.press(key)
			}
		}
	}()
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		var width, height int
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				w, h, _ := term.GetSize(int(os.Stdout.Fd()))
				if w != width || h != height {
					width, height = w, h
					c.mu.Lock()
					c.draw()
					c.mu.Unlock()
				}
			}
		}
	}()
	return c
}
func (c *console) close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	fmt.Print("\033[?25h\033[?1049l")
	c.restore()
}
func (c *console) log(e event) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e.at = time.Now().Format("15:04:05")
	if e.kind == "link" {
		c.state = e.status
	}
	if !c.reviewing && c.selected > 0 {
		c.selected++
	}
	c.rows = append(c.rows, e)
	if len(c.rows) > 300 {
		c.rows = c.rows[1:]
	}
	c.draw()
}
func (c *console) ask(ctx context.Context, title string, labels []string) string {
	m := &menu{title: title, labels: labels, answer: make(chan string, 1)}
	c.mu.Lock()
	if c.menu != nil || c.closed {
		c.mu.Unlock()
		return deny
	}
	c.menu = m
	c.draw()
	c.mu.Unlock()
	select {
	case v := <-m.answer:
		return v
	case <-ctx.Done():
		c.mu.Lock()
		if c.menu == m {
			c.menu = nil
			c.draw()
		}
		c.mu.Unlock()
		return deny
	}
}
func (c *console) items() []event {
	if c.reviewing {
		var entries []event
		for _, r := range c.rules.list() {
			kind := r.Kind
			if kind == "ssh-host" {
				kind = "ssh"
			}
			entries = append(entries, event{kind: kind, status: "rule", text: r.Decision + " · " + r.label(), rule: r.scope})
		}
		return entries
	}
	items := make([]event, len(c.rows))
	for i, e := range c.rows {
		items[len(items)-1-i] = e
	}
	return items
}
func (c *console) press(k byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if c.tty != nil {
		w, h, _ := term.GetSize(int(os.Stdout.Fd()))
		if w < 20 || h < 6 {
			return
		}
		if m := c.menu; m != nil && len([]rune(plain(m.title))) > max(0, h-len(m.labels)-4)*(w-4) {
			if k != 'b' && k != 'n' {
				return
			}
		}
	}
	defer c.draw()
	c.notice = ""
	if m := c.menu; m != nil {
		switch k {
		case 'j':
			m.selected = min(m.selected+1, len(m.labels)-1)
		case 'k':
			m.selected = max(m.selected-1, 0)
		case 'n', 'b':
			m.selected = 0
			fallthrough
		case 13, 10:
			action := m.labels[m.selected]
			c.menu = nil
			if m.answer != nil {
				m.answer <- action
				return
			}
			if m.selected > 0 {
				if err := c.rules.set(m.target, action); err != nil {
					c.notice = "Could not save rule"
				} else {
					c.notice = "Updated · " + m.target.label()
				}
			}
		}
		return
	}
	switch k {
	case 'j':
		c.selected = min(c.selected+1, max(0, len(c.items())-1))
	case 'k':
		c.selected = max(0, c.selected-1)
	case 'g':
		c.selected = 0
	case 'r', 9:
		c.reviewing = !c.reviewing
		c.selected = 0
	case 'e', 13, 10:
		rows := c.items()
		if c.selected < len(rows) && rows[c.selected].rule.Kind != "" {
			target := rows[c.selected].rule
			c.menu = &menu{title: "Edit " + target.Kind + " rule · " + target.label(), labels: target.options(true), target: target}
		} else {
			c.notice = "Select an open, op or SSH request to edit its rule"
		}
	}
}

func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, s)
}
func clip(s string, width int) string {
	if width < 2 {
		return ""
	}
	r := []rune(plain(s))
	if len(r) > width {
		return string(r[:width-1]) + "…"
	}
	return string(r)
}
func (c *console) draw() {
	if c.closed || c.tty == nil {
		return
	}
	w, h, _ := term.GetSize(int(os.Stdout.Fd()))
	if w < 20 || h < 6 {
		return
	}
	var out strings.Builder
	line := func(s string) { out.WriteString(s + "\033[0m\033[K\r\n") }
	out.WriteString("\033[H")
	line("\033[1;36m CROWSNEST  \033[0m" + clip(c.origin, w-26) + "  \033[1;36m" + c.state)
	if m := c.menu; m != nil {
		title := []rune(plain(m.title))
		room := h - len(m.labels) - 4
		if len(title) > max(room, 0)*(w-4) {
			line(" Request too long for this window. Enlarge it or deny.")
			m.selected = 0
		} else {
			for len(title) > 0 {
				n := min(w-4, len(title))
				line("  " + string(title[:n]))
				title = title[n:]
			}
			for i, s := range m.labels {
				prefix := "    "
				if i == m.selected {
					prefix = "\033[1;36m  › "
				}
				line(prefix + clip(s, w-6))
			}
		}
		line("\033[2m " + clip("↑/↓ choose   Enter select   b cancel   q quit", w-2))
	} else {
		tab := "ACTIVITY    r Rules"
		if c.reviewing {
			tab = "RULES    r Activity"
		}
		line(" \033[1m" + tab + "\033[0;2m  " + clip(dialog(), w-26))
		items := c.items()
		c.selected = min(c.selected, max(len(items)-1, 0))
		count := h - 6
		start := max(0, c.selected-count+1)
		for i := start; i < min(start+count, len(items)); i++ {
			e := items[i]
			color := map[string]int{"op": 35, "open": 36, "ssh": 33, "port": 34, "send": 32, "copy": 36}[e.kind]
			if color == 0 {
				color = 37
			}
			status := 32
			switch e.status {
			case "denied", "error":
				status = 31
			case "retry", "pair", "rule":
				status = 33
			}
			cursor := "  "
			if i == c.selected {
				cursor = "› "
			}
			line(fmt.Sprintf("%s\033[2m%-8s\033[0;%dm %-4s \033[1;%dm%-7s\033[0m %s", cursor, e.at, color, e.kind, status, e.status, clip(e.text, w-27)))
		}
		if len(items) == 0 {
			line("  No entries yet.")
		}
		note := c.notice
		if note == "" && len(items) > 0 {
			item := items[c.selected]
			note = item.text
			if item.detail != "" {
				note = item.detail
			} else if item.rule.Kind != "" {
				v := c.rules.get(item.rule)
				if v == "" {
					v = "Ask"
				}
				note = v + " · " + item.rule.label()
			}
		}
		line(" \033[2m" + clip(note, w-3))
		line(" \033[36m" + clip("↑/↓ scroll   g latest   Enter edit   r rules   q quit", w-3))
	}
	out.WriteString("\033[J")
	fmt.Print(out.String())
}
