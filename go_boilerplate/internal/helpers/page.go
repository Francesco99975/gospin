package helpers

import (
	"bytes"
	"context"

	"github.com/a-h/templ"
)

func RenderHTML(ctx context.Context, page templ.Component) ([]byte, error) {
	var buf bytes.Buffer
	if err := page.Render(ctx, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func MustRenderHTML(ctx context.Context, page templ.Component) []byte {
	html, err := RenderHTML(ctx, page)
	if err != nil {
		panic(err)
	}
	return html
}
