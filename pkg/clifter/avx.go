package clifter

import (
	"strings"

	"golang.org/x/arch/x86/x86asm"
)

// opByName maps mnemonics to opcodes, to find the legacy form of a VEX instruction.
var opByName = func() map[string]x86asm.Op {
	m := map[string]x86asm.Op{}
	for op := x86asm.Op(1); op < 0x2000; op++ {
		s := op.String()
		if s == "" || strings.HasPrefix(s, "Op(") {
			continue
		}
		if _, dup := m[s]; !dup {
			m[s] = op
		}
	}
	return m
}()

// vexNoNDS lists the VEX instructions whose operands are those of the legacy form (no extra
// source in VEX.vvvv): moves, conversions, compares into flags, shuffles by immediate.
var vexNoNDS = map[string]bool{
	"MOVAPS": true, "MOVUPS": true, "MOVAPD": true, "MOVUPD": true, "MOVDQA": true, "MOVDQU": true, "LDDQU": true,
	"MOVNTPS": true, "MOVNTDQ": true, "MOVNTPD": true, "MOVD": true, "MOVQ": true,
	"PSHUFD": true, "PSHUFLW": true, "PSHUFHW": true, "EXTRACTPS": true, "PEXTRB": true, "PEXTRW": true,
	"PEXTRD": true, "PEXTRQ": true, "RCPPS": true, "RSQRTPS": true, "SQRTPS": true, "CVTDQ2PS": true,
	"CVTPS2DQ": true, "CVTTPS2DQ": true, "CVTTSS2SI": true, "CVTTSD2SI": true, "CVTSS2SI": true,
	"CVTSD2SI": true, "UCOMISS": true, "UCOMISD": true, "COMISS": true, "COMISD": true, "PTEST": true,
	"MOVMSKPS": true, "MOVMSKPD": true, "PMOVMSKB": true, "ROUNDPS": true, "MOVSHDUP": true, "MOVSLDUP": true,
	"MOVDDUP": true, "LDMXCSR": true, "STMXCSR": true, "PABSD": true,
}

// liftVEX lifts the 128-bit VEX (AVX) instructions through their legacy SSE form: the
// non-destructive source goes into a temporary (vt), the legacy operation runs on it, and the
// temporary becomes the destination. VEX.128 also zeroes bits 128-255 of the destination; this
// backend does not model the upper YMM halves (shortcut: PS4 code seen so far uses no 256-bit
// operations; revisit when a title does).
func (c *cx) liftVEX() bool {
	in := c.in
	name := in.Op.String()
	if len(name) < 2 || name[0] != 'V' {
		return false
	}
	for _, a := range in.Args {
		if r, ok := a.(x86asm.Reg); ok && isYmm(r) {
			c.fail("256-bit AVX %s", name)
			return true
		}
	}
	args := c.argList()
	base := name[1:]
	switch base {
	case "PERMILPS": // imm form: a PSHUFD on floats
		if len(args) == 3 {
			if _, ok := args[2].(x86asm.Imm); ok {
				return c.viaLegacy(x86asm.PSHUFD, args)
			}
		}
		c.fail("VPERMILPS by register")
		return true
	case "BROADCASTSS":
		d := xmmName(args[0].(x86asm.Reg))
		c.p("u32 v = ", c.scalarSrc(args[1], 32), "; for (int i = 0; i < 4; i++) ", d, ".u32[i] = v;")
		return true
	case "CVTPH2PS":
		d := xmmName(args[0].(x86asm.Reg))
		c.p("u64 h = ", c.scalarSrc(args[1], 64), "; for (int i = 0; i < 4; i++) ", d, ".f32[i] = cl_half((u16)(h >> (16 * i)));")
		return true
	case "BLENDVPS", "BLENDVPD", "PBLENDVB": // d, s1, s2, mask
		c.p("xmm_reg_t vt = ", xmmName(args[1].(x86asm.Reg)), ";")
		legacy := opByName[base]
		ok := c.withInst(legacy, []x86asm.Arg{vexTmp, args[2], args[3]}, c.liftSSE2)
		c.p(xmmName(args[0].(x86asm.Reg)), " = vt;")
		return ok
	case "MOVSS", "MOVSD":
		if len(args) == 2 {
			return c.viaLegacy(map[string]x86asm.Op{"MOVSS": x86asm.MOVSS, "MOVSD": x86asm.MOVSD_XMM}[base], args)
		}
		// three registers: low lane from s2, upper lanes from s1
		lane := ".u32[0]"
		if base == "MOVSD" {
			lane = ".u64[0]"
		}
		c.p("xmm_reg_t vt = ", xmmName(args[1].(x86asm.Reg)), "; vt", lane, " = ", xmmName(args[2].(x86asm.Reg)), lane, "; ", xmmName(args[0].(x86asm.Reg)), " = vt;")
		return true
	case "MOVHLPS", "MOVLHPS":
		legacy := opByName[base]
		c.p("xmm_reg_t vt = ", xmmName(args[1].(x86asm.Reg)), ";")
		ok := c.withInst(legacy, []x86asm.Arg{vexTmp, args[2]}, c.liftSSE)
		c.p(xmmName(args[0].(x86asm.Reg)), " = vt;")
		return ok
	case "MOVLPD", "MOVLPS", "MOVHPD", "MOVHPS":
		if len(args) == 2 { // store form
			return c.viaLegacy(opByName[base], args)
		}
		c.p("xmm_reg_t vt = ", xmmName(args[1].(x86asm.Reg)), ";")
		ok := c.withInst(opByName[base], []x86asm.Arg{vexTmp, args[2]}, c.liftSSE)
		c.p(xmmName(args[0].(x86asm.Reg)), " = vt;")
		return ok
	}
	legacy, ok := opByName[base]
	if !ok {
		return false
	}
	if vexNoNDS[base] || len(args) < 3 {
		return c.viaLegacy(legacy, args)
	}
	// Non-destructive source form: Vop d, s1, s2[, imm] = vt = s1; op vt, s2[, imm]; d = vt.
	d, ok := args[0].(x86asm.Reg)
	if !ok || !isXmm(d) {
		return c.viaLegacy(legacy, args)
	}
	c.p("xmm_reg_t vt = ", xmmName(args[1].(x86asm.Reg)), ";")
	rest := append([]x86asm.Arg{vexTmp}, args[2:]...)
	if !c.withInst(legacy, rest, c.liftAnySSE) {
		return false
	}
	c.p(xmmName(d), " = vt;")
	return true
}

func (c *cx) argList() []x86asm.Arg {
	var out []x86asm.Arg
	for _, a := range c.in.Args {
		if a == nil {
			break
		}
		out = append(out, a)
	}
	return out
}

func (c *cx) liftAnySSE() bool { return c.liftSSE() || c.liftSSE2() || c.liftX87() }

func (c *cx) viaLegacy(op x86asm.Op, args []x86asm.Arg) bool {
	return c.withInst(op, args, c.liftAnySSE)
}

// withInst runs lift on a copy of the instruction with another opcode and operands.
func (c *cx) withInst(op x86asm.Op, args []x86asm.Arg, lift func() bool) bool {
	saved := c.in
	in := c.in
	in.Op = op
	in.Args = x86asm.Args{}
	copy(in.Args[:], args)
	c.in = in
	defer func() { c.in = saved }()
	return lift()
}

// liftBMI lifts the VEX-encoded BMI1 integer instructions and the other non-vector extras.
func (c *cx) liftBMI() bool {
	in := c.in
	args := in.Args
	switch in.Op {
	case x86asm.ANDN:
		d := c.operand(args[0], 0)
		a := c.operand(args[1], d.bits)
		b := c.operand(args[2], d.bits)
		c.p(utype(d.bits), " r = ~", a.read(), " & ", b.read(), "; fl_logic", n(d.bits), "(ctx, r);")
		c.p(d.write("r"))
		return true
	case x86asm.BEXTR:
		d := c.operand(args[0], 0)
		s := c.operand(args[1], d.bits)
		k := c.operand(args[2], d.bits)
		c.p("u64 v = ", s.read(), ", ctl = ", k.read(), "; unsigned st = ctl & 0xff, ln = (ctl >> 8) & 0xff;")
		c.p("u64 r = st >= ", n(d.bits), " ? 0 : v >> st; if (ln < 64) r &= (1ULL << ln) - 1;")
		c.p("ctx->zf = r == 0; ctx->cf = ctx->of = 0;")
		c.p(d.write("r"))
		return true
	case x86asm.BLSR, x86asm.BLSI, x86asm.BLSMSK:
		d := c.operand(args[0], 0)
		s := c.operand(args[1], d.bits)
		T := utype(d.bits)
		c.p(T, " v = ", s.read(), ", r;")
		switch in.Op {
		case x86asm.BLSR:
			c.p("r = v & (v - 1); ctx->cf = v == 0;")
		case x86asm.BLSI:
			c.p("r = v & ((", T, ")0 - v); ctx->cf = v != 0;")
		default:
			c.p("r = v ^ (v - 1); ctx->cf = v == 0;")
		}
		c.p("ctx->zf = r == 0; ctx->sf = (u8)(r >> ", n(d.bits-1), "); ctx->of = 0;")
		c.p(d.write("r"))
		return true
	case x86asm.MOVBE:
		d := c.operand(args[0], 0)
		s := c.operand(args[1], d.bits)
		sw := map[int]string{16: "__builtin_bswap16", 32: "__builtin_bswap32", 64: "__builtin_bswap64"}[d.bits]
		c.p(d.write(sw + "(" + s.read() + ")"))
		return true
	case x86asm.JRCXZ, x86asm.JECXZ:
		rel := args[0].(x86asm.Rel)
		r := "ctx->rcx"
		if in.Op == x86asm.JECXZ {
			r = "(u32)ctx->rcx"
		}
		c.p("if (", r, " == 0) {")
		c.branch(uint64(int64(c.next) + int64(rel)))
		c.p("}")
		return true
	case x86asm.PUSHFQ:
		c.p("u64 f = 0x202 | ctx->cf | (u64)ctx->pf << 2 | (u64)ctx->af << 4 | (u64)ctx->zf << 6 | (u64)ctx->sf << 7 | (u64)ctx->df << 10 | (u64)ctx->of << 11;")
		c.p("ctx->rsp -= 8; SST64(ctx->rsp, f);")
		return true
	case x86asm.POPFQ:
		c.p("u64 f = SLD64(ctx->rsp); ctx->rsp += 8;")
		c.p("ctx->cf = f & 1; ctx->pf = (f >> 2) & 1; ctx->af = (f >> 4) & 1; ctx->zf = (f >> 6) & 1; ctx->sf = (f >> 7) & 1; ctx->df = (f >> 10) & 1; ctx->of = (f >> 11) & 1;")
		return true
	case x86asm.FCMOVNE, x86asm.FCMOVE, x86asm.FCMOVB, x86asm.FCMOVNB, x86asm.FCMOVBE, x86asm.FCMOVNBE, x86asm.FCMOVU, x86asm.FCMOVNU:
		cc := map[x86asm.Op]string{x86asm.FCMOVNE: "CC_NE", x86asm.FCMOVE: "CC_E", x86asm.FCMOVB: "CC_B", x86asm.FCMOVNB: "CC_AE",
			x86asm.FCMOVBE: "CC_BE", x86asm.FCMOVNBE: "CC_A", x86asm.FCMOVU: "CC_P", x86asm.FCMOVNU: "CC_NP"}[in.Op]
		src := args[1].(x86asm.Reg)
		c.p("if (", cc, ") FST(0) = FST(", stIdx(src), ");")
		return true
	case x86asm.CMPXCHG16B:
		ea := c.newEA(args[0].(x86asm.Mem))
		c.p("u128 exp = ((u128)ctx->rdx << 64) | ctx->rax, des = ((u128)ctx->rcx << 64) | ctx->rbx;")
		c.p("u128 cur = exp; u8 ok = __atomic_compare_exchange_n((u128 *)GPTR(", ea, "), &cur, des, 0, __ATOMIC_SEQ_CST, __ATOMIC_SEQ_CST);")
		c.p("ctx->zf = ok; if (!ok) { ctx->rax = (u64)cur; ctx->rdx = (u64)(cur >> 64); }")
		return true
	case x86asm.CMPSB, x86asm.CMPSW, x86asm.CMPSD, x86asm.CMPSQ:
		return c.cmpsOp()
	}
	return false
}

// cmpsOp lifts CMPS with REPE/REPNE or none (DF honoured).
func (c *cx) cmpsOp() bool {
	in := c.in
	bits := map[x86asm.Op]int{x86asm.CMPSB: 8, x86asm.CMPSW: 16, x86asm.CMPSD: 32, x86asm.CMPSQ: 64}[in.Op]
	rep, repn := false, false
	for _, p := range in.Prefix {
		if p == 0 {
			break
		}
		switch p & 0xff {
		case x86asm.PrefixREP:
			rep = true
		case x86asm.PrefixREPN:
			repn = true
		}
	}
	N, T := n(bits), utype(bits)
	c.p("s64 st = ctx->df ? -", n(bits/8), " : ", n(bits/8), ";")
	one := T + " a = LD" + N + "(ctx->rsi), b = LD" + N + "(ctx->rdi); fl_sub" + N + "(ctx, a, b, (" + T + ")(a - b), 0); ctx->rsi += st; ctx->rdi += st;"
	switch {
	case rep:
		c.p("while (ctx->rcx) { ", one, " ctx->rcx--; if (!ctx->zf) break; }")
	case repn:
		c.p("while (ctx->rcx) { ", one, " ctx->rcx--; if (ctx->zf) break; }")
	default:
		c.p("{ ", one, " }")
	}
	return true
}
