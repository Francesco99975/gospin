// page_test.go
package helpers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// templ.ComponentFunc adapts a function, so no fake type or .templ file is needed.
func writes(chunks ...string) templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		for _, c := range chunks {
			if _, err := io.WriteString(w, c); err != nil {
				return err
			}
		}
		return nil
	})
}

func failsAfter(partial string, err error) templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		if _, werr := io.WriteString(w, partial); werr != nil {
			return werr
		}
		return err
	})
}

// Both functions should render identically, so they share the success cases.
var renderers = []struct {
	name   string
	render func(context.Context, templ.Component) ([]byte, error)
}{
	{"RenderHTML", RenderHTML},
	{"MustRenderHTML", func(ctx context.Context, c templ.Component) ([]byte, error) {
		return MustRenderHTML(ctx, c), nil
	}},
}

func TestRender_Success(t *testing.T) {
	t.Parallel()

	large := strings.Repeat("<li>item</li>", 100_000)
	tests := []struct {
		name string
		page templ.Component
		want string
	}{
		{"single write", writes("<div>test content</div>"), "<div>test content</div>"},
		{"multiple writes", writes("<ul>", "<li>a</li>", "</ul>"), "<ul><li>a</li></ul>"},
		{"no output", writes(), ""},
		{"unicode", writes("<p>è 世界 🔐</p>"), "<p>è 世界 🔐</p>"},
		{"large", writes(large), large},
		{"not escaped again", templ.Raw("<b>&amp;</b>"), "<b>&amp;</b>"},
		{"nop component", templ.NopComponent, ""},
		{"joined components", templ.Join(writes("a"), writes("b")), "ab"},
	}

	for _, r := range renderers {
		for _, tt := range tests {
			t.Run(r.name+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				got, err := r.render(t.Context(), tt.page)
				require.NoError(t, err)
				assert.Equal(t, tt.want, string(got))
			})
		}
	}
}

func TestRenderHTML_Error(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("render failed")

	tests := []struct{ name, partial string }{
		{"before any output", ""},
		{"after partial output", "<div>half a pa"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := RenderHTML(t.Context(), failsAfter(tt.partial, sentinel))
			assert.ErrorIs(t, err, sentinel)
			// Partial HTML must never reach the caller.
			assert.Nil(t, got)
		})
	}
}

// The panic value must be the error itself, so recover middleware can inspect it.
func TestMustRenderHTML_PanicsWithOriginalError(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("boom")

	defer func() {
		err, ok := recover().(error)
		require.True(t, ok, "expected a panic carrying an error")
		assert.ErrorIs(t, err, sentinel)
	}()
	MustRenderHTML(t.Context(), failsAfter("<p>", sentinel))
}

type ctxKey struct{}

// Values set by middleware (CSRF token, user, nonce) must reach the component.
func TestRender_PassesContext(t *testing.T) {
	t.Parallel()
	page := templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		v, _ := ctx.Value(ctxKey{}).(string)
		_, err := io.WriteString(w, v)
		return err
	})
	ctx := context.WithValue(t.Context(), ctxKey{}, "token-123")

	for _, r := range renderers {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			got, err := r.render(ctx, page)
			require.NoError(t, err)
			assert.Equal(t, "token-123", string(got))
		})
	}
}

// templ.Raw components do not check the context, but generated templates do,
// so a ComponentFunc stands in for one here.
func TestRenderHTML_CancelledContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	page := templ.ComponentFunc(func(ctx context.Context, _ io.Writer) error {
		return ctx.Err()
	})

	got, err := RenderHTML(ctx, page)
	assert.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, got)
	assert.PanicsWithError(t, context.Canceled.Error(), func() { MustRenderHTML(ctx, page) })
}

// A later render must not overwrite bytes returned by an earlier one.
func TestRender_ResultsAreIndependent(t *testing.T) {
	t.Parallel()
	for _, r := range renderers {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			first, err := r.render(t.Context(), writes("first"))
			require.NoError(t, err)
			second, err := r.render(t.Context(), writes("other"))
			require.NoError(t, err)

			assert.Equal(t, "first", string(first))
			assert.Equal(t, "other", string(second))
		})
	}
}

// Each goroutine renders different content, so a shared buffer would show up.
func TestRender_Concurrent(t *testing.T) {
	t.Parallel()
	var wg sync.WaitGroup
	for i := range 1000 {
		r := renderers[i%len(renderers)]
		wg.Go(func() {
			want := fmt.Sprintf("<p>%d</p>", i)
			got, err := r.render(t.Context(), writes("<p>", fmt.Sprint(i), "</p>"))
			assert.NoError(t, err)
			assert.Equal(t, want, string(got))
		})
	}
	wg.Wait()
}

func BenchmarkRender(b *testing.B) {
	sizes := []struct {
		name string
		size int
	}{{"small", 64}, {"64KiB", 64 << 10}}

	for _, r := range renderers {
		for _, s := range sizes {
			b.Run(r.name+"/"+s.name, func(b *testing.B) {
				page := templ.Raw(string(bytes.Repeat([]byte("x"), s.size)))
				ctx := b.Context()
				b.ReportAllocs()
				for b.Loop() {
					_, _ = r.render(ctx, page)
				}
			})
		}
	}
}
