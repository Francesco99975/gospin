// helpers_test.go
package helpers

import (
	"math"
	"slices"
	"strconv"
	"testing"
)

func isEven(n int) bool { return n%2 == 0 }

func TestMapSlice2(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   []int
		want []string
	}{
		{"nil", nil, []string{}},
		{"empty", []int{}, []string{}},
		{"single", []int{7}, []string{"7"}},
		{"order preserved", []int{3, -1, 0}, []string{"3", "-1", "0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			orig := slices.Clone(tt.in)
			got := MapSlice(tt.in, strconv.Itoa)
			// Always non-nil, so it encodes to [] in JSON rather than null.
			if got == nil {
				t.Error("got nil slice")
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if !slices.Equal(tt.in, orig) {
				t.Error("input was modified")
			}
		})
	}
}

func TestMapSliceCallsOncePerElementInOrder(t *testing.T) {
	t.Parallel()
	var seen []int
	MapSlice([]int{1, 2, 3}, func(n int) int { seen = append(seen, n); return n })
	if want := []int{1, 2, 3}; !slices.Equal(seen, want) {
		t.Errorf("calls = %v, want %v", seen, want)
	}
}

func TestFoldSlice2(t *testing.T) {
	t.Parallel()
	// Not commutative, so it checks both traversal and argument order.
	concat := func(v int, acc string) string { return acc + strconv.Itoa(v) }

	tests := []struct {
		name    string
		in      []int
		initial string
		want    string
	}{
		{"nil returns initial", nil, "x", "x"},
		{"empty returns initial", []int{}, "x", "x"},
		{"single", []int{1}, "x", "x1"},
		{"left to right", []int{1, 2, 3}, "", "123"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := FoldSlice(tt.in, concat, tt.initial); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFilteredSlice2(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   []int
		want []int // nil means the result must be nil
	}{
		{"nil", nil, nil},
		{"empty", []int{}, nil},
		{"no matches", []int{1, 3}, nil},
		{"all match", []int{2, 4}, []int{2, 4}},
		{"mixed with duplicates", []int{4, 1, 2, 4, 3}, []int{4, 2, 4}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			orig := slices.Clone(tt.in)
			got := FilteredSlice(tt.in, isEven)
			if !slices.Equal(got, tt.want) || (got == nil) != (tt.want == nil) {
				t.Errorf("got %#v, want %#v", got, tt.want)
			}
			if !slices.Equal(tt.in, orig) {
				t.Error("input was modified")
			}
		})
	}
}

func TestFilteredSliceReturnsCopy(t *testing.T) {
	t.Parallel()
	in := []int{2, 4}
	got := FilteredSlice(in, isEven)
	got[0] = 99
	if in[0] != 2 {
		t.Error("result aliases the input")
	}
}

func TestSortSlice2(t *testing.T) {
	t.Parallel()
	ascending := func(a, b int) bool { return a < b }
	descending := func(a, b int) bool { return a > b }

	tests := []struct {
		name string
		in   []int
		less func(a, b int) bool
		want []int
	}{
		{"nil", nil, ascending, nil},
		{"empty", []int{}, ascending, []int{}},
		{"single", []int{1}, ascending, []int{1}},
		{"sorted", []int{1, 2, 3}, ascending, []int{1, 2, 3}},
		{"reversed", []int{3, 2, 1}, ascending, []int{1, 2, 3}},
		{"duplicates and negatives", []int{2, -5, 2, 0}, ascending, []int{-5, 0, 2, 2}},
		{"extremes", []int{math.MaxInt, 0, math.MinInt}, ascending, []int{math.MinInt, 0, math.MaxInt}},
		{"descending", []int{1, 3, 2}, descending, []int{3, 2, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := slices.Clone(tt.in)
			SortSlice(got, tt.less)
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAnyAllFirstWhere(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		in        []int
		any, all  bool
		first     int
		wantFound bool
	}{
		{"nil", nil, false, true, 0, false},
		{"empty", []int{}, false, true, 0, false},
		{"none match", []int{1, 3}, false, false, 0, false},
		{"all match", []int{4, 2}, true, true, 4, true},
		{"some match", []int{1, 6, 8}, true, false, 6, true},
		{"zero is a real match", []int{1, 0}, true, false, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Any(tt.in, isEven); got != tt.any {
				t.Errorf("Any = %v, want %v", got, tt.any)
			}
			if got := All(tt.in, isEven); got != tt.all {
				t.Errorf("All = %v, want %v", got, tt.all)
			}
			got, found := FirstWhere(tt.in, isEven)
			if got != tt.first || found != tt.wantFound {
				t.Errorf("FirstWhere = (%d, %v), want (%d, %v)", got, found, tt.first, tt.wantFound)
			}
		})
	}
}

func TestShortCircuit(t *testing.T) {
	t.Parallel()
	in := []int{1, 2, 3, 4}
	tests := []struct {
		name string
		run  func(test func(int) bool)
		pred func(int) bool
	}{
		{"Any", func(f func(int) bool) { Any(in, f) }, isEven},
		{"FirstWhere", func(f func(int) bool) { FirstWhere(in, f) }, isEven},
		{"All", func(f func(int) bool) { All(in, f) }, func(n int) bool { return n < 2 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			tt.run(func(n int) bool { calls++; return tt.pred(n) })
			if calls != 2 {
				t.Errorf("predicate called %d times, want 2", calls)
			}
		})
	}
}

func TestTake(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   []int
		n    int
		want []int
	}{
		{"zero", []int{1, 2, 3}, 0, []int{}},
		{"partial", []int{1, 2, 3}, 2, []int{1, 2}},
		{"exact length", []int{1, 2, 3}, 3, []int{1, 2, 3}},
		{"over length", []int{1, 2, 3}, 10, []int{1, 2, 3}},
		{"nil input", nil, 5, nil},
		// Assumed contract: negative n is clamped to 0, like large n is clamped.
		{"negative", []int{1, 2, 3}, -1, []int{}},
		{"min int", []int{1, 2, 3}, math.MinInt, []int{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("panicked: %v", r)
				}
			}()
			if got := Take(tt.in, tt.n); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// Documents current behaviour: Take returns a view, not a copy.
func TestTakeSharesBackingArray(t *testing.T) {
	t.Parallel()
	in := []int{1, 2, 3}
	got := Take(in, 2)

	got[0] = 99
	if in[0] != 99 {
		t.Error("expected a write through the result to reach the input")
	}
	_ = append(got, 100)
	if in[2] != 100 {
		t.Error("expected append on the result to overwrite the input")
	}
}

func FuzzSliceHelpers(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{3, 1, 2, 2})

	f.Fuzz(func(t *testing.T, in []byte) {
		even := func(b byte) bool { return b%2 == 0 }

		sorted := slices.Clone(in)
		SortSlice(sorted, func(a, b byte) bool { return a < b })
		want := slices.Clone(in)
		slices.Sort(want)
		if !slices.Equal(sorted, want) {
			t.Fatalf("SortSlice = %v, want %v", sorted, want)
		}

		filtered := FilteredSlice(in, even)
		if !All(filtered, even) {
			t.Fatal("FilteredSlice kept a non-matching element")
		}
		if Any(in, even) != (len(filtered) > 0) {
			t.Fatal("Any disagrees with FilteredSlice")
		}
	})
}

func TestMapSlice(t *testing.T) {
	t.Run("int to string", func(t *testing.T) {
		input := []int{1, 2, 3}
		result := MapSlice(input, func(i int) string { return strconv.Itoa(i * 10) })
		expected := []string{"10", "20", "30"}
		assertEqualSlice(t, result, expected)
	})

	t.Run("square", func(t *testing.T) {
		input := []int{1, 2, 3}
		result := MapSlice(input, func(i int) int { return i * i })
		expected := []int{1, 4, 9}
		assertEqualSlice(t, result, expected)
	})

	t.Run("empty", func(t *testing.T) {
		result := MapSlice([]int{}, func(i int) string { return "x" })
		if len(result) != 0 {
			t.Errorf("expected empty, got %v", result)
		}
	})
}

func TestFoldSlice(t *testing.T) {
	t.Run("sum", func(t *testing.T) {
		input := []int{1, 2, 3, 4}
		result := FoldSlice(input, func(a, acc int) int { return a + acc }, 0)
		if result != 10 {
			t.Errorf("got %d, want 10", result)
		}
	})

	t.Run("product", func(t *testing.T) {
		input := []int{2, 3, 4}
		result := FoldSlice(input, func(a, acc int) int { return a * acc }, 1)
		if result != 24 {
			t.Errorf("got %d, want 24", result)
		}
	})

	t.Run("concat strings", func(t *testing.T) {
		input := []string{"a", "b", "c"}
		result := FoldSlice(input, func(s, acc string) string { return acc + s }, "")
		if result != "abc" {
			t.Errorf("got %q, want %q", result, "abc")
		}
	})

	t.Run("empty slice", func(t *testing.T) {
		var input []int
		result := FoldSlice(input, func(a, acc int) int { return a + acc }, 42)
		if result != 42 {
			t.Errorf("got %d, want 42", result)
		}
	})
}

func TestFilteredSlice(t *testing.T) {
	input := []int{1, 2, 3, 4, 5, 6}
	result := FilteredSlice(input, func(i int) bool { return i%2 == 0 })
	expected := []int{2, 4, 6}
	assertEqualSlice(t, result, expected)
}

func TestSortSlice(t *testing.T) {
	t.Run("ints ascending", func(t *testing.T) {
		data := []int{3, 1, 4, 1, 5}
		SortSlice(data, func(a, b int) bool { return a < b })
		expected := []int{1, 1, 3, 4, 5}
		assertEqualSlice(t, data, expected)
	})

	t.Run("strings by length", func(t *testing.T) {
		data := []string{"apple", "hi", "banana", "a"}
		SortSlice(data, func(a, b string) bool { return len(a) < len(b) })
		expected := []string{"a", "hi", "apple", "banana"}
		assertEqualSlice(t, data, expected)
	})
}

// Generic helper to compare slices
func assertEqualSlice[T comparable](t *testing.T, got, want []T) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("len: got %d, want %d", len(got), len(want))
		return
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("at [%d]: got %v, want %v", i, got[i], want[i])
		}
	}
}

// ——————————————————— BENCHMARKS ———————————————————

func benchmarkMapSlice(b *testing.B, size int) {
	data := make([]int, size)
	for i := range data {
		data[i] = i
	}

	for b.Loop() {
		_ = MapSlice(data, func(x int) int { return x * 2 })
	}
}

func BenchmarkMapSlice_10(b *testing.B)   { benchmarkMapSlice(b, 10) }
func BenchmarkMapSlice_100(b *testing.B)  { benchmarkMapSlice(b, 100) }
func BenchmarkMapSlice_1K(b *testing.B)   { benchmarkMapSlice(b, 1_000) }
func BenchmarkMapSlice_10K(b *testing.B)  { benchmarkMapSlice(b, 10_000) }
func BenchmarkMapSlice_100K(b *testing.B) { benchmarkMapSlice(b, 100_000) }

func benchmarkFoldSlice(b *testing.B, size int) {
	data := make([]int, size)
	for i := range data {
		data[i] = 1
	}

	for b.Loop() {
		_ = FoldSlice(data, func(a, acc int) int { return a + acc }, 0)
	}
}

func BenchmarkFoldSlice_10(b *testing.B)   { benchmarkFoldSlice(b, 10) }
func BenchmarkFoldSlice_100(b *testing.B)  { benchmarkFoldSlice(b, 100) }
func BenchmarkFoldSlice_1K(b *testing.B)   { benchmarkFoldSlice(b, 1_000) }
func BenchmarkFoldSlice_10K(b *testing.B)  { benchmarkFoldSlice(b, 10_000) }
func BenchmarkFoldSlice_100K(b *testing.B) { benchmarkFoldSlice(b, 100_000) }

func benchmarkFilteredSlice(b *testing.B, size int) {
	data := make([]int, size)
	for i := range data {
		data[i] = i
	}

	for b.Loop() {
		_ = FilteredSlice(data, func(x int) bool { return x%2 == 0 })
	}
}

func BenchmarkFilteredSlice_10(b *testing.B)   { benchmarkFilteredSlice(b, 10) }
func BenchmarkFilteredSlice_100(b *testing.B)  { benchmarkFilteredSlice(b, 100) }
func BenchmarkFilteredSlice_1K(b *testing.B)   { benchmarkFilteredSlice(b, 1_000) }
func BenchmarkFilteredSlice_10K(b *testing.B)  { benchmarkFilteredSlice(b, 10_000) }
func BenchmarkFilteredSlice_100K(b *testing.B) { benchmarkFilteredSlice(b, 100_000) }

func benchmarkSortSlice(b *testing.B, size int) {
	for b.Loop() {
		b.StopTimer()
		data := make([]int, size)
		for j := range data {
			data[j] = size - j // worst-case reverse order
		}
		b.StartTimer()
		SortSlice(data, func(a, b int) bool { return a < b })
	}
}

func BenchmarkSortSlice_10(b *testing.B)   { benchmarkSortSlice(b, 10) }
func BenchmarkSortSlice_100(b *testing.B)  { benchmarkSortSlice(b, 100) }
func BenchmarkSortSlice_1K(b *testing.B)   { benchmarkSortSlice(b, 1_000) }
func BenchmarkSortSlice_10K(b *testing.B)  { benchmarkSortSlice(b, 10_000) }
func BenchmarkSortSlice_100K(b *testing.B) { benchmarkSortSlice(b, 100_000) }
