package notification

import (
	"bytes"
	"errors"
	"fmt"
	"text/template"
	"text/template/parse"
	"time"
)

// Limits for chair-edited templates (conference overrides and bulk emails). Without them
// {{range 1000000}} turns a few bytes of template into gigabytes of output, or burns CPU forever.
const (
	maxEmailOutput   = 256 << 10       // bytes of rendered subject or body
	maxTemplateSteps = 100_000         // range iterations + template calls per execution
	templateTimeout  = 2 * time.Second // wall clock per execution
)

var (
	errEmailTooLarge = fmt.Errorf("The template produces too much text (more than %d KB). Remove loops that repeat output.", maxEmailOutput>>10)
	errTemplateSlow  = errors.New("The template takes too long to render. Remove large or nested loops.")
)

// stepFunc is called at the start of every range iteration and every template body (see guard).
const stepFunc = "lcStep"

// execGuard bounds one execution of a template: output size, number of steps and time.
type execGuard struct {
	buf      bytes.Buffer
	max      int
	steps    int
	deadline time.Time
	err      error
}

func newGuard(max int) *execGuard {
	return &execGuard{max: max, deadline: time.Now().Add(templateTimeout)}
}

func (g *execGuard) fail(err error) error {
	if g.err == nil {
		g.err = err
	}
	return g.err
}

// Write implements io.Writer for Execute; it fails once the output exceeds the limit.
func (g *execGuard) Write(p []byte) (int, error) {
	if g.buf.Len()+len(p) > g.max {
		return 0, g.fail(errEmailTooLarge)
	}
	if time.Now().After(g.deadline) {
		return 0, g.fail(errTemplateSlow)
	}
	return g.buf.Write(p)
}

func (g *execGuard) step() (string, error) {
	g.steps++
	if g.steps > maxTemplateSteps || (g.steps%64 == 0 && time.Now().After(g.deadline)) {
		return "", g.fail(errTemplateSlow)
	}
	return "", nil
}

// install registers the step function and inserts a call to it at the start of every range body and
// every template body (so loops and recursive {{template}} calls are bounded, even without output).
func (g *execGuard) install(t *template.Template) error {
	t.Funcs(template.FuncMap{stepFunc: g.step})
	tick, err := template.New("step").Funcs(template.FuncMap{stepFunc: g.step}).Parse("{{" + stepFunc + "}}")
	if err != nil {
		return err
	}
	node := tick.Tree.Root.Nodes[0]
	for _, tt := range t.Templates() {
		if tt.Tree != nil && tt.Tree.Root != nil {
			insertSteps(tt.Tree.Root, node)
			tt.Tree.Root.Nodes = append([]parse.Node{node.Copy()}, tt.Tree.Root.Nodes...)
		}
	}
	return nil
}

func insertSteps(list *parse.ListNode, tick parse.Node) {
	if list == nil {
		return
	}
	for _, n := range list.Nodes {
		switch n := n.(type) {
		case *parse.ListNode:
			insertSteps(n, tick)
		case *parse.IfNode:
			insertSteps(n.List, tick)
			insertSteps(n.ElseList, tick)
		case *parse.WithNode:
			insertSteps(n.List, tick)
			insertSteps(n.ElseList, tick)
		case *parse.RangeNode:
			insertSteps(n.List, tick)
			insertSteps(n.ElseList, tick)
			if n.List != nil {
				n.List.Nodes = append([]parse.Node{tick.Copy()}, n.List.Nodes...)
			}
		}
	}
}

// execute runs t with data under the guard and returns the output.
func (g *execGuard) execute(t *template.Template, data any) (string, error) {
	if err := g.install(t); err != nil {
		return "", err
	}
	if err := t.Execute(g, data); err != nil {
		if g.err != nil {
			return "", g.err // report the limit, not the template position of the guard
		}
		return "", err
	}
	return g.buf.String(), nil
}
