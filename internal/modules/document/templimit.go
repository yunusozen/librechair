package document

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"text/template/parse"
	"time"
)

// Limits for executing chair-edited document templates. Without them {{range 1000000}} turns a few
// bytes of template into gigabytes of HTML, or burns CPU forever without output.
const (
	maxDocOutput     = 2 << 20         // bytes of rendered body HTML (plus the embedded images, see newDocGuard)
	maxTemplateSteps = 100_000         // range iterations + template calls per execution
	templateTimeout  = 5 * time.Second // wall clock per execution
)

var (
	errDocTooLarge  = fmt.Errorf("The template produces too much HTML (more than %d MB). Remove loops that repeat content.", maxDocOutput>>20)
	errTemplateSlow = errors.New("The template takes too long to render. Remove large or nested loops.")
)

// stepFunc is called at the start of every range iteration and every template body (see install).
const stepFunc = "lcStep"

// execGuard bounds one execution of a template: output size, number of steps and time.
type execGuard struct {
	ctx      context.Context
	buf      bytes.Buffer
	max      int
	steps    int
	deadline time.Time
	err      error
}

// newDocGuard allows maxDocOutput bytes of HTML plus each embedded image (data URI) twice, so that
// templates placing an uploaded background or signature themselves are not cut off.
func newDocGuard(ctx context.Context, d Data) *execGuard {
	images := len(d.QRCode) + len(d.BackgroundURL) + len(d.SignatureURL)
	deadline := time.Now().Add(templateTimeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	return &execGuard{ctx: ctx, max: maxDocOutput + 2*images, deadline: deadline}
}

func (g *execGuard) fail(err error) error {
	if g.err == nil {
		g.err = err
	}
	return g.err
}

func (g *execGuard) expired() bool { return time.Now().After(g.deadline) || g.ctx.Err() != nil }

// Write implements io.Writer for Execute; it fails once the output exceeds the limit.
func (g *execGuard) Write(p []byte) (int, error) {
	if g.buf.Len()+len(p) > g.max {
		return 0, g.fail(errDocTooLarge)
	}
	if g.expired() {
		return 0, g.fail(errTemplateSlow)
	}
	return g.buf.Write(p)
}

// step returns an empty attribute so that it renders as nothing in every html/template context.
func (g *execGuard) step() (template.HTMLAttr, error) {
	g.steps++
	if g.steps > maxTemplateSteps || (g.steps%64 == 0 && g.expired()) {
		return "", g.fail(errTemplateSlow)
	}
	return "", nil
}

// install registers the step function and inserts a call to it at the start of every range body and
// every template body (so loops and recursive {{template}} calls are bounded, even without output).
// It must run before the first Execute (html/template escapes the trees then).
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
func (g *execGuard) execute(t *template.Template, data any) ([]byte, error) {
	if err := g.install(t); err != nil {
		return nil, err
	}
	if err := t.Execute(g, data); err != nil {
		if g.err != nil {
			return nil, g.err // report the limit, not the template position of the guard
		}
		return nil, err
	}
	return g.buf.Bytes(), nil
}
