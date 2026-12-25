package project

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/remote/interaction"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// Answering in a chat (.design/remote-into-projects.md, "要补的能力" ①): a
// permission approval has buttons where the chat can show them; everything a
// thread asks is otherwise answered by replying in the chat. While a chat has
// a request waiting, its next message is the answer.

type askOption struct{ label, description string }

type askQuestion struct {
	question string
	multi    bool
	options  []askOption
}

// askItems reads the questions of an AskUserQuestion input; a request without
// any is the one question it was asked with (fallback).
func askItems(input map[string]any, fallback string) []askQuestion {
	var out []askQuestion
	qs, _ := input["questions"].([]any)
	for _, raw := range qs {
		m, _ := raw.(map[string]any)
		q := askQuestion{}
		q.question, _ = m["question"].(string)
		if q.question == "" {
			continue
		}
		q.multi, _ = m["multiSelect"].(bool)
		opts, _ := m["options"].([]any)
		for _, o := range opts {
			om, _ := o.(map[string]any)
			label, _ := om["label"].(string)
			if label == "" {
				continue
			}
			desc, _ := om["description"].(string)
			q.options = append(q.options, askOption{label: label, description: strings.TrimSpace(desc)})
		}
		out = append(out, q)
	}
	if len(out) == 0 && strings.TrimSpace(fallback) != "" {
		out = []askQuestion{{question: fallback}}
	}
	return out
}

// requestText is how a chat is asked a request: what the thread wants, and
// how to answer by replying.
func requestText(e db.ThreadEvent, p requestPayload) string {
	switch e.Kind {
	case db.EvApproval:
		return msgcat.Text(msgcat.KeyRelayApprovalText, approvalBody(e, p), decisionCode(p.RequestID))
	case db.EvAsk:
		qs := askItems(p.Input, e.Content)
		var lines []string
		for i, q := range qs {
			head := q.question
			if len(qs) > 1 {
				head = msgcat.Text(msgcat.KeyRelayAskQuestionN, i+1, q.question)
			}
			lines = append(lines, head)
			for j, o := range q.options {
				if o.description != "" {
					lines = append(lines, msgcat.Text(msgcat.KeyRelayAskOptionWithDesc, j+1, o.label, o.description))
				} else {
					lines = append(lines, msgcat.Text(msgcat.KeyRelayAskOption, j+1, o.label))
				}
			}
		}
		hint := msgcat.Text(msgcat.KeyRelayAskHintOne)
		if len(qs) > 1 {
			hint = msgcat.Text(msgcat.KeyRelayAskHintMany)
		}
		for _, q := range qs {
			if q.multi {
				hint += msgcat.Text(msgcat.KeyRelayAskHintMulti)
				break
			}
		}
		hint += msgcat.Text(msgcat.KeyRelayAskHintOwnWords, decisionCode(p.RequestID))
		return strings.Join(append(lines, hint), "\n")
	}
	return e.Content
}

// approvalBody is what an approval asks for; with buttons it is the whole
// prompt. It is never shortened: the person approving sees the whole command
// and every argument, since the summary (e.Content, describeTool) keeps only a
// first line. A Bash command that its summary already shows whole keeps the
// one-line form.
func approvalBody(e db.ThreadEvent, p requestPayload) string {
	var body string
	command, _ := p.Input["command"].(string)
	command = strings.TrimSpace(command)
	switch {
	case p.Tool == "Bash" && command != "":
		if e.Content == msgcat.Text(msgcat.KeyRelayToolRun, command) && !strings.Contains(command, "`") {
			body = msgcat.Text(msgcat.KeyRelayApprovePrefix, e.Content)
		} else {
			body = msgcat.Text(msgcat.KeyRelayApproveCommand, interaction.CodeBlock(command))
		}
	default:
		body = msgcat.Text(msgcat.KeyRelayApprovePrefix, e.Content)
		if args := strings.TrimRight(interaction.ToolInputText(p.Input), "\n"); args != "" {
			body += "\n" + args
		}
	}
	if reason := strings.TrimSpace(p.Reason); reason != "" {
		body += "\n" + reason
	}
	return body
}

// requestTakes reports whether a chat's message, without a request's code, is
// one of the request's own answers: y, always or n for an approval; for a
// question whose every part has options, an option's number or label (one
// line per question when there are several). Words of its own need the code.
func requestTakes(ev db.ThreadEvent, text string) bool {
	switch ev.Kind {
	case db.EvApproval:
		_, ok := interaction.ApprovalChoice(text)
		return ok
	case db.EvAsk:
		var p requestPayload
		_ = json.Unmarshal([]byte(ev.Payload), &p)
		return asksTake(askItems(p.Input, ev.Content), text)
	}
	return false
}

func asksTake(qs []askQuestion, text string) bool {
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(qs) == 0 || len(lines) != len(qs) {
		return false
	}
	for i, q := range qs {
		if !optionsTake(q, lines[i]) {
			return false
		}
	}
	return true
}

// optionsTake is whether s picks options of q: a label, or numbers in range
// (several only for a multi-select).
func optionsTake(q askQuestion, s string) bool {
	for _, o := range q.options {
		if strings.EqualFold(o.label, s) {
			return true
		}
	}
	return len(q.options) > 0 && pickOptions(q, s) != s
}

// approvalReply reads a chat's reply to an approval: y, always or n; any
// other words deny it and tell the thread what to do instead (said after the
// request's code).
func approvalReply(text string) Answer {
	ans := Answer{Via: db.SourceIM}
	choice, ok := interaction.ApprovalChoice(text)
	switch {
	case !ok:
		ans.Answer = strings.TrimSpace(text)
	case choice == ChoiceAllow:
		ans.Allow = true
	case choice == ChoiceAllowThread:
		ans.Allow, ans.Scope = true, "thread"
	}
	return ans
}

// askReply reads a chat's reply to a question: one line per question (or the
// whole reply for one question), each an option's number, several numbers
// for a multi-select, or the user's own words.
func askReply(qs []askQuestion, text string) Answer {
	ans := Answer{Allow: true, Via: db.SourceIM}
	text = strings.TrimSpace(text)
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	switch {
	case len(qs) == 1:
		ans.Answers = map[string]string{qs[0].question: pickOptions(qs[0], text)}
	case len(qs) > 1 && len(lines) == len(qs):
		ans.Answers = map[string]string{}
		for i, q := range qs {
			ans.Answers[q.question] = pickOptions(q, lines[i])
		}
	default:
		// Not one line per question: it all answers the first (settleAsk).
		ans.Answer = text
	}
	return ans
}

// pickOptions turns "2" (or "1,3" for a multi-select) into the options'
// labels; anything else is the answer as written.
func pickOptions(q askQuestion, s string) string {
	fields := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '，' || r == '、' })
	if len(fields) == 0 || (len(fields) > 1 && !q.multi) {
		return s
	}
	labels := make([]string, 0, len(fields))
	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 1 || n > len(q.options) {
			return s
		}
		labels = append(labels, q.options[n-1].label)
	}
	return strings.Join(labels, ", ")
}
