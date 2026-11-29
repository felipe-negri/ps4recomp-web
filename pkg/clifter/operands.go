// Package clifter lifts x86-64 instructions to C for the web (Emscripten/wasm64) backend.
//
// Every recompiled function is `void fn_0x<addr>(GuestContext *ctx)`; the guest registers,
// flags and vector registers live in ctx (pkg/runtime/core/recomp_context.h) and guest memory
// is reached through ctx->mem_base (recomp_c_lifter.h). The calling convention towards the
// runtime is the one of the runtime's own C dispatcher (recomp_dispatch without
// RECOMP_ARM64_ASM): a guest CALL pushes the return address and calls the target's C function;
// RET pops it and returns.
package clifter

import (
	"fmt"
	"strconv"

	"golang.org/x/arch/x86/x86asm"
)

var gprNames = [16]string{"rax", "rcx", "rdx", "rbx", "rsp", "rbp", "rsi", "rdi",
	"r8", "r9", "r10", "r11", "r12", "r13", "r14", "r15"}

// gpr describes a general purpose register operand: the GuestContext field and the slice of it.
type gpr struct {
	field string // ctx field, e.g. "ctx->rax"
	bits  int    // 8, 16, 32, 64
	high8 bool   // AH, CH, DH, BH
}

func gprOf(r x86asm.Reg) (gpr, bool) {
	switch {
	case r >= x86asm.AL && r <= x86asm.BL:
		return gpr{"ctx->" + gprNames[r-x86asm.AL], 8, false}, true
	case r >= x86asm.AH && r <= x86asm.BH:
		return gpr{"ctx->" + gprNames[r-x86asm.AH], 8, true}, true
	case r >= x86asm.SPB && r <= x86asm.DIB:
		return gpr{"ctx->" + gprNames[4+r-x86asm.SPB], 8, false}, true
	case r >= x86asm.R8B && r <= x86asm.R15B:
		return gpr{"ctx->" + gprNames[8+r-x86asm.R8B], 8, false}, true
	case r >= x86asm.AX && r <= x86asm.R15W:
		return gpr{"ctx->" + gprNames[r-x86asm.AX], 16, false}, true
	case r >= x86asm.EAX && r <= x86asm.R15L:
		return gpr{"ctx->" + gprNames[r-x86asm.EAX], 32, false}, true
	case r >= x86asm.RAX && r <= x86asm.R15:
		return gpr{"ctx->" + gprNames[r-x86asm.RAX], 64, false}, true
	}
	return gpr{}, false
}

func isXmm(r x86asm.Reg) bool { return (r >= x86asm.X0 && r <= x86asm.X15) || r == vexTmp }
func isYmm(r x86asm.Reg) bool { return r >= x86asm.Y0 && r <= x86asm.Y15 }
func isX87(r x86asm.Reg) bool { return r >= x86asm.F0 && r <= x86asm.F7 }

// vexTmp stands for the temporary "vt" of a VEX instruction lifted through its legacy form
// (avx.go): XMM31 does not exist outside AVX-512, which the PS4 CPU lacks.
const vexTmp = x86asm.X31

func xmmName(r x86asm.Reg) string {
	if r == vexTmp {
		return "vt"
	}
	return "ctx->xmm[" + strconv.Itoa(int(r-x86asm.X0)) + "]"
}

func utype(bits int) string { return "u" + strconv.Itoa(bits) }
func stype(bits int) string { return "s" + strconv.Itoa(bits) }

func mask(bits int) uint64 {
	if bits >= 64 {
		return ^uint64(0)
	}
	return (uint64(1) << bits) - 1
}

// readGPR returns a C expression of type u<bits> holding the register value.
func readGPR(g gpr) string {
	switch {
	case g.high8:
		return "((u8)(" + g.field + " >> 8))"
	case g.bits == 64:
		return g.field
	}
	return "((" + utype(g.bits) + ")" + g.field + ")"
}

// writeGPR returns the C statement that writes v (any integer expression) to the register with
// the x86 rules: 32-bit writes zero the upper half, 8/16-bit writes merge.
func writeGPR(g gpr, v string) string {
	switch {
	case g.high8:
		return g.field + " = (" + g.field + " & ~0xff00ULL) | ((u64)(u8)(" + v + ") << 8);"
	case g.bits == 64:
		return g.field + " = (u64)(" + v + ");"
	case g.bits == 32:
		return g.field + " = (u32)(" + v + ");"
	}
	return g.field + " = (" + g.field + " & ~" + hex(mask(g.bits)) + "ULL) | (" + utype(g.bits) + ")(" + v + ");"
}

func hex(v uint64) string { return "0x" + strconv.FormatUint(v, 16) }

// imm returns the immediate truncated to bits as a C literal.
func imm(v int64, bits int) string { return hex(uint64(v)&mask(bits)) + "ULL" }

// effAddr returns the C expression of the effective address of m (u64).
func effAddr(m x86asm.Mem, nextPC uint64, addrSize int) string {
	// The decoder keeps the 32-bit displacement zero-extended; x86-64 sign-extends it.
	m.Disp = int64(int32(m.Disp))
	if m.Base == x86asm.RIP {
		return hex(uint64(int64(nextPC)+m.Disp)) + "ULL"
	}
	s := ""
	add := func(t string) {
		if s != "" {
			s += " + "
		}
		s += t
	}
	if m.Base != 0 {
		g, ok := gprOf(m.Base)
		if !ok {
			panic(fmt.Sprintf("bad base %v", m.Base))
		}
		add(readGPR(g))
	}
	if m.Index != 0 {
		g, ok := gprOf(m.Index)
		if !ok {
			panic(fmt.Sprintf("bad index %v", m.Index))
		}
		if m.Scale > 1 {
			add("(u64)" + readGPR(g) + " * " + strconv.Itoa(int(m.Scale)))
		} else {
			add("(u64)" + readGPR(g))
		}
	}
	if m.Disp != 0 || s == "" {
		add(hex(uint64(m.Disp)) + "ULL")
	}
	s = "(u64)(" + s + ")"
	if addrSize == 32 {
		s = "(u64)(u32)" + s
	}
	switch m.Segment {
	case x86asm.FS:
		s = "(ctx->fs_base + " + s + ")"
	case x86asm.GS:
		s = "(ctx->gs_base + " + s + ")"
	}
	return s
}

// stackRel reports whether m addresses the guest stack (RSP-based), which needs no volatile.
func stackRel(m x86asm.Mem) bool { return m.Base == x86asm.RSP && m.Segment == 0 }

func ldMacro(m x86asm.Mem, bits int) string {
	if stackRel(m) {
		return "SLD" + strconv.Itoa(bits)
	}
	return "LD" + strconv.Itoa(bits)
}

func stMacro(m x86asm.Mem, bits int) string {
	if stackRel(m) {
		return "SST" + strconv.Itoa(bits)
	}
	return "ST" + strconv.Itoa(bits)
}

// effAddrMem is effAddr of [RBP + disp] (tests).
func effAddrMem(disp int64) string {
	return effAddr(x86asm.Mem{Base: x86asm.RBP, Disp: disp}, 0, 64)
}
