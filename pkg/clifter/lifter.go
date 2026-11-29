package clifter

import (
	"fmt"
	"strconv"
	"strings"

	"ps4-recomp/pkg/disasm"

	"golang.org/x/arch/x86/x86asm"
)

// Lifter lifts instructions of one image. Known holds the entry addresses that have a
// recompiled function (fn_0x<addr>), shims included.
type Lifter struct {
	Known map[uint64]bool
}

// ErrUnsupported is wrapped by Lift for instructions the C backend does not lift.
type ErrUnsupported struct{ What string }

func (e *ErrUnsupported) Error() string { return "unsupported: " + e.What }

// FnName is the C symbol of the recompiled function at addr.
func FnName(addr uint64) string { return "fn_0x" + strconv.FormatUint(addr, 16) }

// Label is the C label of the block at addr inside its function.
func Label(addr uint64) string { return "L_" + strconv.FormatUint(addr, 16) }

type cx struct {
	l    *Lifter
	sb   *strings.Builder
	in   x86asm.Inst
	pc   uint64
	next uint64
	fn   *disasm.Function
	nea  int
	err  error
}

func (c *cx) p(s ...string) {
	c.sb.WriteString("    ")
	for _, x := range s {
		c.sb.WriteString(x)
	}
	c.sb.WriteByte('\n')
}

func (c *cx) fail(format string, a ...any) {
	if c.err == nil {
		c.err = &ErrUnsupported{fmt.Sprintf(format, a...)}
	}
}

// loc is a resolved integer operand (register or memory) of a given width.
type loc struct {
	reg   bool
	g     gpr
	mem   x86asm.Mem
	ea    string // name of the C variable with the effective address
	bits  int
	isImm bool
	imm   int64
}

func (c *cx) newEA(m x86asm.Mem) string {
	name := "ea" + strconv.Itoa(c.nea)
	c.nea++
	c.p("u64 ", name, " = ", effAddr(m, c.next, c.in.AddrSize), ";")
	return name
}

// operand resolves arg with width bits (0 = the register's own width / MemBytes*8).
func (c *cx) operand(arg x86asm.Arg, bits int) loc {
	switch a := arg.(type) {
	case x86asm.Reg:
		g, ok := gprOf(a)
		if !ok {
			c.fail("register %v", a)
			return loc{reg: true, bits: 64, g: gpr{field: "ctx->rax", bits: 64}}
		}
		if bits == 0 {
			bits = g.bits
		}
		return loc{reg: true, g: g, bits: bits}
	case x86asm.Mem:
		if bits == 0 {
			bits = c.in.MemBytes * 8
		}
		return loc{mem: a, ea: c.newEA(a), bits: bits}
	case x86asm.Imm:
		return loc{isImm: true, imm: int64(a), bits: bits}
	}
	c.fail("operand %v", arg)
	return loc{isImm: true, bits: 64}
}

func (l loc) read() string {
	switch {
	case l.isImm:
		return "(" + utype(l.bits) + ")" + imm(l.imm, l.bits)
	case l.reg:
		if l.bits != l.g.bits {
			return "((" + utype(l.bits) + ")" + readGPR(l.g) + ")"
		}
		return readGPR(l.g)
	}
	if l.bits == 128 {
		panic("128-bit integer read")
	}
	return "(" + utype(l.bits) + ")" + ldMacro(l.mem, l.bits) + "(" + l.ea + ")"
}

func (l loc) write(v string) string {
	if l.reg {
		return writeGPR(l.g, v)
	}
	return stMacro(l.mem, l.bits) + "(" + l.ea + ", " + v + ");"
}

func ccName(op x86asm.Op) (string, bool) {
	s := op.String()
	for _, p := range []string{"CMOV", "SET", "J"} {
		if strings.HasPrefix(s, p) {
			cc := s[len(p):]
			switch cc {
			case "O", "NO", "B", "AE", "E", "NE", "BE", "A", "S", "NS", "P", "NP", "L", "GE", "LE", "G":
				return "CC_" + cc, true
			}
		}
	}
	return "", false
}

// Lift appends the C statements of inst to sb. fn is the function being emitted.
func (l *Lifter) Lift(sb *strings.Builder, fn *disasm.Function, inst disasm.Instruction) error {
	c := &cx{l: l, sb: sb, in: inst.Inst, pc: inst.Address, next: inst.Address + uint64(inst.Inst.Len), fn: fn}
	var body strings.Builder
	c.sb = &body
	func() {
		defer func() {
			if r := recover(); r != nil {
				c.fail("panic: %v", r)
			}
		}()
		c.lift()
	}()
	if c.err != nil {
		return c.err
	}
	sb.WriteString("    { // ")
	sb.WriteString(hex(inst.Address))
	sb.WriteString(": ")
	sb.WriteString(strings.ReplaceAll(inst.Inst.String(), "*/", "* /"))
	sb.WriteString("\n")
	sb.WriteString(body.String())
	sb.WriteString("    }\n")
	return nil
}

func (c *cx) hasLock() bool {
	for _, p := range c.in.Prefix {
		if p == 0 {
			break
		}
		if p&0xff == x86asm.PrefixLOCK {
			return true
		}
	}
	return false
}

// branch emits the transfer to target: goto for a block of fn, else a tail call.
func (c *cx) branch(target uint64) {
	if c.fn != nil && c.fn.Blocks[target] != nil {
		c.p("goto ", Label(target), ";")
		return
	}
	c.tailTo(hex(target)+"ULL", target, true)
}

// tailTo emits a tail transfer (JMP out of the function): the target returns to our caller.
func (c *cx) tailTo(expr string, target uint64, direct bool) {
	if direct && c.l.Known[target] {
		c.p(FnName(target), "(ctx); return;")
		return
	}
	c.p("CL_DISPATCH(", expr, "); return;")
}

func (c *cx) call(expr string, target uint64, direct bool) {
	c.p("ctx->rsp -= 8; SST64(ctx->rsp, ", hex(c.next), "ULL);")
	if direct && c.l.Known[target] {
		c.p(FnName(target), "(ctx);")
		return
	}
	c.p("CL_DISPATCH(", expr, ");")
}

func (c *cx) lift() {
	in := c.in
	args := in.Args
	op := in.Op

	if cc, ok := ccName(op); ok {
		switch {
		case strings.HasPrefix(op.String(), "J"):
			rel, ok := args[0].(x86asm.Rel)
			if !ok {
				c.fail("jcc form")
				return
			}
			c.p("if (", cc, ") {")
			c.branch(uint64(int64(c.next) + int64(rel)))
			c.p("}")
		case strings.HasPrefix(op.String(), "SET"):
			d := c.operand(args[0], 8)
			c.p(d.write(cc))
		default: // CMOV: a 32-bit CMOV writes (zero-extends) the destination either way.
			d := c.operand(args[0], 0)
			s := c.operand(args[1], d.bits)
			c.p(utype(d.bits), " v = ", d.read(), ";")
			c.p("if (", cc, ") v = ", s.read(), ";")
			c.p(d.write("v"))
		}
		return
	}

	switch op {
	case x86asm.NOP, x86asm.FWAIT, x86asm.PAUSE, x86asm.PREFETCHT0, x86asm.PREFETCHT1, x86asm.PREFETCHT2,
		x86asm.PREFETCHNTA, x86asm.LFENCE, x86asm.SFENCE:
		return
	case x86asm.MFENCE:
		c.p("__atomic_thread_fence(__ATOMIC_SEQ_CST);")
		return
	case x86asm.UD2, x86asm.HLT:
		c.p("recomp_unsupported_instruction(", hex(c.pc), "ULL, ", hex(c.fnEntry()), "ULL, \"", in.Op.String(), "\"); return;")
		return
	case x86asm.INT:
		if v, ok := args[0].(x86asm.Imm); ok && v == 0x41 {
			return // Orbis debugger break
		}
		c.p("recomp_unsupported_instruction(", hex(c.pc), "ULL, ", hex(c.fnEntry()), "ULL, \"INT\"); return;")
		return

	case x86asm.JMP:
		switch a := args[0].(type) {
		case x86asm.Rel:
			c.branch(uint64(int64(c.next) + int64(a)))
		case x86asm.Reg, x86asm.Mem:
			t := c.operand(a, 64)
			c.p("u64 t = ", t.read(), ";")
			c.localJumpTable("t")
			c.p("CL_DISPATCH(t); return;")
		default:
			c.fail("jmp form")
		}
		return
	case x86asm.CALL:
		switch a := args[0].(type) {
		case x86asm.Rel:
			t := uint64(int64(c.next) + int64(a))
			c.call(hex(t)+"ULL", t, true)
		case x86asm.Reg, x86asm.Mem:
			t := c.operand(a, 64)
			c.p("u64 t = ", t.read(), ";")
			c.call("t", 0, false)
		default:
			c.fail("call form")
		}
		return
	case x86asm.RET:
		n := uint64(8)
		if len(args) > 0 && args[0] != nil {
			if v, ok := args[0].(x86asm.Imm); ok {
				n += uint64(v)
			}
		}
		c.p("ctx->rsp += ", strconv.FormatUint(n, 10), "; return;")
		return
	case x86asm.LEAVE:
		c.p("ctx->rsp = ctx->rbp; ctx->rbp = SLD64(ctx->rsp); ctx->rsp += 8;")
		return
	case x86asm.PUSH:
		bits := in.DataSize
		if bits == 32 {
			bits = 64
		}
		s := c.operand(args[0], bits)
		c.p("u", strconv.Itoa(bits), " v = ", s.read(), ";")
		c.p("ctx->rsp -= ", strconv.Itoa(bits/8), "; SST", strconv.Itoa(bits), "(ctx->rsp, v);")
		return
	case x86asm.POP:
		bits := in.DataSize
		if bits == 32 {
			bits = 64
		}
		c.p("u", strconv.Itoa(bits), " v = SLD", strconv.Itoa(bits), "(ctx->rsp); ctx->rsp += ", strconv.Itoa(bits/8), ";")
		d := c.operand(args[0], bits)
		c.p(d.write("v"))
		return
	}

	if c.liftInt() || c.liftSSE() || c.liftSSE2() || c.liftX87() || c.liftVEX() || c.liftBMI() {
		return
	}
	c.fail("%s", in.String())
}

func (c *cx) fnEntry() uint64 {
	if c.fn == nil {
		return 0
	}
	return c.fn.EntryAddr
}

// localJumpTable emits a switch over the blocks an indirect JMP inside fn can reach.
func (c *cx) localJumpTable(v string) {
	if c.fn == nil {
		return
	}
	var targets []uint64
	if jt, ok := c.fn.JumpTables[c.pc]; ok && len(jt) > 0 {
		seen := map[uint64]bool{}
		for _, t := range jt {
			if c.fn.Blocks[t] != nil && !seen[t] {
				seen[t] = true
				targets = append(targets, t)
			}
		}
	} else if len(c.fn.Blocks) > 1 && len(c.fn.Blocks) <= 512 {
		for _, t := range c.fn.BlockOrder {
			if c.fn.Blocks[t] != nil {
				targets = append(targets, t)
			}
		}
	}
	if len(targets) == 0 {
		return
	}
	c.p("switch (", v, ") {")
	for _, t := range targets {
		c.p("case ", hex(t), "ULL: goto ", Label(t), ";")
	}
	c.p("}")
}
