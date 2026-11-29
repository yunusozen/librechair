package document

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The PDF renderer is a real browser, so chair templates must not be able to make it load or navigate
// to anything (blind SSRF: a <meta http-equiv="refresh"> to an internal URL bypasses the CSP, which
// only governs sub-resources). sanitizeBody removes everything that can fetch, navigate or run code
// from the rendered body HTML. Defence in depth: the page also carries a strict CSP, and the
// renderers run without network access (see internal/platform/pdf and docker-compose.yml).

// droppedElements are removed together with their content.
var droppedElements = map[string]bool{
	"meta": true, "base": true, "link": true, "script": true, "noscript": true, "iframe": true, "frame": true,
	"frameset": true, "object": true, "embed": true, "applet": true, "form": true, "portal": true, "fencedframe": true,
	"template": true, "audio": true, "video": true, "source": true, "track": true,
	// SVG/SMIL elements that can change attributes (e.g. href) after sanitizing, or run code
	"animate": true, "set": true, "animatemotion": true, "animatetransform": true, "handler": true, "listener": true,
}

// urlAttributes hold URLs (in any namespace, e.g. xlink:href on SVG <image>/<use>); only data: URLs
// and #fragments are kept.
var urlAttributes = map[string]bool{
	"src": true, "href": true, "srcset": true, "action": true, "formaction": true, "poster": true, "background": true,
	"data": true, "cite": true, "longdesc": true, "usemap": true, "ping": true, "manifest": true, "codebase": true,
	"lowsrc": true, "dynsrc": true, "imagesrcset": true,
}

// droppedAttributes are removed whatever their value.
var droppedAttributes = map[string]bool{"http-equiv": true, "srcdoc": true}

// safeURL keeps data: URLs (embedded images, fonts) and in-page #fragments.
func safeURL(v string) bool {
	v = strings.TrimSpace(v)
	// browsers ignore ASCII whitespace and control characters inside the scheme ("jav\tascript:")
	v = strings.Map(func(r rune) rune {
		if r <= ' ' {
			return -1
		}
		return r
	}, v)
	if strings.HasPrefix(v, "#") {
		return true
	}
	return len(v) >= 5 && strings.EqualFold(v[:5], "data:")
}

func cleanAttrs(attrs []html.Attribute) []html.Attribute {
	out := attrs[:0]
	for _, a := range attrs {
		key := strings.ToLower(a.Key)
		if i := strings.LastIndexByte(key, ':'); i >= 0 { // xlink:href and friends
			key = key[i+1:]
		}
		switch {
		case strings.HasPrefix(key, "on"), droppedAttributes[key]:
			continue
		case urlAttributes[key] && !safeURL(a.Val):
			continue
		}
		out = append(out, a)
	}
	return out
}

func cleanNode(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		switch c.Type {
		case html.ElementNode:
			if droppedElements[strings.ToLower(c.Data)] {
				n.RemoveChild(c)
			} else {
				c.Attr = cleanAttrs(c.Attr)
				cleanNode(c)
			}
		case html.CommentNode, html.DoctypeNode:
			n.RemoveChild(c)
		default:
			cleanNode(c)
		}
		c = next
	}
}

// sanitizeBody parses rendered template HTML as the content of <body> and returns it without
// elements and attributes that can fetch, navigate or run code.
func sanitizeBody(body []byte) (string, error) {
	ctx := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(bytes.NewReader(body), ctx)
	if err != nil {
		return "", err
	}
	root := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	cleanNode(root)
	var b strings.Builder
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if err := html.Render(&b, c); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}
