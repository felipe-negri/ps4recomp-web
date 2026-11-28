// Command opstats lists the x86 opcodes (with operand shapes) of the reachable code of an ELF.
package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"ps4-recomp/pkg/disasm"
	"ps4-recomp/pkg/elfloader"

	"golang.org/x/arch/x86/x86asm"
)

func shape(a x86asm.Arg) string {
	switch v := a.(type) {
	case x86asm.Reg:
		switch {
		case v >= x86asm.X0 && v <= x86asm.X15:
			return "x"
		case v >= x86asm.Y0 && v <= x86asm.Y15:
			return "y"
		case v >= x86asm.F0 && v <= x86asm.F7:
			return "st"
		}
		return "r"
	case x86asm.Mem:
		return "m"
	case x86asm.Imm:
		return "i"
	case x86asm.Rel:
		return "rel"
	}
	return "?"
}

func main() {
	loaded, err := elfloader.LoadELF(os.Args[1])
	if err != nil {
		panic(err)
	}
	d, err := disasm.NewDisassembler(loaded)
	if err != nil {
		panic(err)
	}
	funcs, err := d.DiscoverReachable(disasm.SeedEntryPoints(loaded, false), nil)
	if err != nil {
		panic(err)
	}
	cnt := map[string]int{}
	for _, f := range funcs {
		fn, _, err := d.DisasmFunction(f.Addr)
		if err != nil || fn == nil {
			continue
		}
		for _, b := range fn.Blocks {
			for _, in := range b.Insts {
				var s []string
				for _, a := range in.Inst.Args {
					if a == nil {
						break
					}
					s = append(s, shape(a))
				}
				p := ""
				for _, pr := range in.Inst.Prefix {
					if pr == 0 {
						break
					}
					if pr&0xff == 0xf0 || pr&0xff == 0xf3 || pr&0xff == 0xf2 {
						p += pr.String() + " "
					}
				}
				cnt[p+in.Inst.Op.String()+" "+strings.Join(s, ",")+fmt.Sprintf(" /%d", in.Inst.DataSize)]++
			}
		}
	}
	keys := make([]string, 0, len(cnt))
	for k := range cnt {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return cnt[keys[i]] > cnt[keys[j]] })
	for _, k := range keys {
		fmt.Printf("%7d %s\n", cnt[k], k)
	}
}
