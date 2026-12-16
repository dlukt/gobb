package markdown

import (
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func htmlToText(rendered string) string {
	context := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := xhtml.ParseFragment(strings.NewReader(rendered), context)
	if err != nil {
		return ""
	}
	var out strings.Builder
	for _, node := range nodes {
		appendText(&out, node)
	}
	return strings.Join(strings.Fields(out.String()), " ")
}

func appendText(out *strings.Builder, node *xhtml.Node) {
	switch node.Type {
	case xhtml.TextNode:
		out.WriteString(node.Data)
	case xhtml.ElementNode:
		if node.Data == "img" {
			if alt, ok := attribute(node, "alt"); ok {
				out.WriteString(alt)
				out.WriteByte(' ')
			}
			return
		}
		block := isBlockElement(node.Data)
		if block {
			out.WriteByte(' ')
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			appendText(out, child)
		}
		if block {
			out.WriteByte(' ')
		}
	}
}

func isBlockElement(name string) bool {
	switch name {
	case "p", "br", "hr", "blockquote", "ul", "ol", "li",
		"pre", "table", "thead", "tbody", "tr", "th", "td",
		"h1", "h2", "h3", "h4", "h5", "h6":
		return true
	default:
		return false
	}
}
