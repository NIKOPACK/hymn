package filelane_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/filelane"
)

func TestPropertyFileLaneUnicodeCharClassOverlap(t *testing.T) {
	t.Parallel()

	const seed uint64 = 0xf11e0005
	rng := rand.New(rand.NewPCG(seed, seed^0x1234))
	pool := []rune{'甲', '乙', '丙', '丁', '戊', '己', 'α', 'β', 'ж', 'з', 'a', 'b'}

	sampleSubset := func() map[rune]struct{} {
		size := 1 + rng.IntN(4)
		set := make(map[rune]struct{}, size)
		for len(set) < size {
			r := pool[rng.IntN(len(pool))]
			set[r] = struct{}{}
		}
		return set
	}

	buildClass := func(set map[rune]struct{}) string {
		var b strings.Builder
		b.WriteByte('[')
		for r := range set {
			b.WriteRune(r)
		}
		b.WriteByte(']')
		return b.String()
	}

	for trial := range 100 {
		setA := sampleSubset()
		setB := sampleSubset()
		wantOverlap := false
		for r := range setA {
			if _, ok := setB[r]; ok {
				wantOverlap = true
				break
			}
		}

		dir := fmt.Sprintf("pkg_%d", trial%5)
		patA := dir + "/" + buildClass(setA) + ".go"
		patB := dir + "/" + buildClass(setB) + ".go"

		gotAB := filelane.PathsOverlap(patA, patB)
		gotBA := filelane.PathsOverlap(patB, patA)
		if gotAB != gotBA {
			t.Fatalf("trial=%d: symmetry violated for (%q, %q): AB=%v BA=%v", trial, patA, patB, gotAB, gotBA)
		}
		if gotAB != wantOverlap {
			t.Fatalf("trial=%d: PathsOverlap(%q, %q) = %v, want %v", trial, patA, patB, gotAB, wantOverlap)
		}
	}
}
