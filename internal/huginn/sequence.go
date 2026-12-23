package huginn

import (
	"regexp"
	"strings"
)

var (
	// listItemRe is a line of a numbered or bulleted list.
	listItemRe = regexp.MustCompile(`^([ \t]*)(\d+[.)]|[-*•])[ \t]+(.+)$`)
	// thenRe finds the words between "do A, then B". Whether what follows is
	// work to do is checked apart, so "what happens then" isn't split.
	// "next" and "finally" need a pause before them: "my next review" has none.
	thenRe = regexp.MustCompile(`(?i)[,;.!?]?\s+(?:and\s+)?then\b[,:]?\s+|(?:^|[,;.!?]\s+|\n\s*|\s+and\s+)(?:next|finally|afterwards|after that|then)\b[,:]?\s+|;\s+`)
	// actionRe matches a part that asks for something to be done.
	actionRe = regexp.MustCompile(`(?i)^(?:(?:please|also|now|finally|lastly|then|and|(?:can|could|would) you|i(?:'d| would) like you to|i (?:want|need) you to|help me)[,:]?\s+)*` +
		`(?:add|analy[sz]e|answer|arrange|ask|book|brainstorm|build|calculate|call|cancel|change|check|choose|clean|collect|combine|compare|compile|compute|contrast|convert|copy|correct|count|create|critique|debug|decide|define|delete|describe|design|determine|develop|discuss|do|download|draft|draw|edit|email|estimate|evaluate|examine|explain|explore|export|extract|figure out|fill|find|fix|format|gather|generate|get|give|go|group|highlight|identify|implement|improve|install|investigate|invite|list|locate|look|make|measure|merge|move|name|open|order|organi[sz]e|outline|pick|plan|play|post|predict|prepare|print|prioriti[sz]e|produce|proofread|propose|prove|provide|put|rank|rate|read|recommend|record|refactor|remind|remove|rename|reorder|replace|reply|report|research|review|revise|rewrite|run|save|say|schedule|search|select|send|set|share|show|simplify|sketch|solve|sort|split|start|state|stop|suggest|sum|summari[sz]e|tell|test|track|transcribe|translate|try|turn|update|upload|use|verify|visit|walk|write)\b`)
	// detailRe matches "Title: under 60 characters": a label and what it
	// should be, which describes the result rather than asking for work.
	detailRe = regexp.MustCompile(`^[^\s:]+(?:\s+[^\s:]+){0,3}:(?:\s|$)`)
	// conditionRe matches the start of "if the build fails, then …".
	conditionRe = regexp.MustCompile(`(?i)(?:^|[.!?;,\n]\s*)(?:if|when|whenever|once|unless)\b[^.!?;\n]*$`)
)

// sequence returns the parts of a request to do in order: the tasks of a
// list, or "do A, then B, then C". A list that only describes the result,
// such as the fields each card needs or what to avoid, has no parts.
func sequence(msg string) []string {
	if steps := listedTasks(msg); len(steps) >= 2 {
		return steps
	}
	var steps []string
	add := func(part string) {
		part = strings.Trim(strings.Join(strings.Fields(part), " "), ",.;:")
		if len(strings.Fields(part)) >= 2 {
			steps = append(steps, part)
		}
	}
	start := 0
	for _, m := range thenRe.FindAllStringIndex(msg, -1) {
		if !actionRe.MatchString(msg[m[1]:]) || conditionRe.MatchString(msg[start:m[0]]) {
			continue
		}
		end := m[0]
		if msg[end] == '?' {
			end++
		}
		add(msg[start:end])
		start = m[1]
	}
	add(msg[start:])
	return steps
}

// listedTasks returns a list's items when they're work to do. Numbers
// already say an order, so numbered items count unless they describe the
// result; bullets are as often requirements, so every one has to ask for
// something. The request before the list is a part of its own, unless it
// only introduces it ("Plan my week:").
func listedTasks(msg string) []string {
	var intro, steps []string
	indent := -1
	open := false // the last line belongs to an item
	for _, line := range strings.Split(msg, "\n") {
		text := strings.TrimSpace(line)
		m := listItemRe.FindStringSubmatch(line)
		switch {
		case m != nil && (indent < 0 || len(m[1]) <= indent):
			indent = len(m[1])
			item := strings.TrimSpace(m[3])
			action := actionRe.MatchString(item)
			numbered := m[2][0] >= '0' && m[2][0] <= '9'
			if !action && (!numbered || detailRe.MatchString(item)) {
				return nil
			}
			steps = append(steps, strings.Trim(item, ",.;:"))
			open = true
		case text == "":
			open = false
		case indent < 0:
			intro = append(intro, text)
		case open && m == nil && strings.TrimLeft(line, " \t") != line:
			// The rest of an item that wraps onto an indented line.
			steps[len(steps)-1] += " " + strings.Trim(text, ",.;:")
		}
	}
	if len(steps) == 0 {
		return nil
	}
	if lead := strings.Join(intro, " "); actionRe.MatchString(lead) && !strings.HasSuffix(lead, ":") {
		steps = append([]string{strings.Trim(lead, ",.;:")}, steps...)
	}
	return steps
}
