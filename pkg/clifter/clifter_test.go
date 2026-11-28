package clifter

import (
	"strings"
	"testing"

	"ps4-recomp/pkg/disasm"
	"ps4-recomp/pkg/elfloader"
)

// TestLiftHelloWorld lifts every reachable instruction of the repository's hello_world.elf: the
// C backend must cover all of them (scripts/test-web-hello.sh runs the result).
func TestLiftHelloWorld(t *testing.T) {
	loaded, err := elfloader.LoadELF("../../hello_world.elf")
	if err != nil {
		t.Skip(err)
	}
	d, err := disasm.NewDisassembler(loaded)
	if err != nil {
		t.Fatal(err)
	}
	funcs, err := d.DiscoverReachable(disasm.SeedEntryPoints(loaded, false), nil)
	if err != nil {
		t.Fatal(err)
	}
	known := map[uint64]bool{}
	for _, f := range funcs {
		known[f.Addr] = true
	}
	l := &Lifter{Known: known}
	var sb strings.Builder
	n, bad := 0, map[string]int{}
	for _, f := range funcs {
		fn, _, err := d.DisasmFunction(f.Addr)
		if err != nil || fn == nil {
			continue
		}
		for _, b := range fn.Blocks {
			for _, in := range b.Insts {
				sb.Reset()
				n++
				if err := l.Lift(&sb, fn, in); err != nil {
					bad[in.Inst.Op.String()+": "+err.Error()]++
				}
			}
		}
	}
	if len(bad) > 0 {
		t.Errorf("%d instructions lifted, unsupported: %v", n, bad)
	}
}

func TestDisplacementSignExtended(t *testing.T) {
	m := effAddrMem(0xffffff78)
	if !strings.Contains(m, "0xffffffffffffff78ULL") {
		t.Fatalf("displacement not sign-extended: %s", m)
	}
}
