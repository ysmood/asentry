package email

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// markdown is what agents write in. It leaves out HTML and links that run
// scripts, as goldmark does unless told otherwise.
var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(imagesAsLinks{}, 1))),
)

// toHTML is an agent's text as HTML.
func toHTML(s string) (string, error) {
	var b bytes.Buffer

	err := markdown.Convert([]byte(s), &b)

	return b.String(), err
}

// imagesAsLinks shows an image as a link to it. The reader's mail program would
// fetch an image by itself, from wherever an agent, or a page it read, says,
// which can be made to give something away.
type imagesAsLinks struct{}

// RegisterFuncs implements renderer.NodeRenderer.
func (r imagesAsLinks) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindImage, r.render)
}

func (imagesAsLinks) render(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		_, err := w.WriteString("</a>")

		return ast.WalkContinue, err
	}

	var to []byte
	if img, ok := n.(*ast.Image); ok {
		to = util.EscapeHTML(util.URLEscape(img.Destination, true))
	}

	// Only to the web, as links that run scripts aren't left out here.
	if !bytes.HasPrefix(to, []byte("https://")) && !bytes.HasPrefix(to, []byte("http://")) {
		to = nil
	}

	_, err := w.WriteString(`<a href="` + string(to) + `">Image: `)

	return ast.WalkContinue, err
}

// nameLimit is how long the name of a session may be. Mail programs show about as
// much.
const nameLimit = 80

// line is s in one line, with nothing in it that could end a mail's header.
func line(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}

		return r
	}, s)

	return strings.Join(strings.Fields(s), " ")
}

// shorten cuts the line s to the limit, between words if it can.
func shorten(s string) string {
	if utf8.RuneCountInString(s) <= nameLimit {
		return s
	}

	s = string([]rune(s)[:nameLimit-3])
	if i := strings.LastIndexByte(s, ' '); i > len(s)/2 {
		s = s[:i]
	}

	return s + "..."
}
