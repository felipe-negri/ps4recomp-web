package clifter

import (
	"strconv"

	"golang.org/x/arch/x86/x86asm"
)

func n(bits int) string { return strconv.Itoa(bits) }

// atomicRMW reports whether the instruction is a LOCK-prefixed memory read-modify-write.
func (c *cx) lockedMem(d loc) bool { return !d.reg && c.hasLock() }

func (c *cx) liftInt() bool {
	in := c.in
	args := in.Args
	switch in.Op {
	case x86asm.MOV:
		if r, ok := args[0].(x86asm.Reg); ok && (isSegReg(r)) {
			return true // segment register writes are ignored (flat model)
		}
		if r, ok := args[1].(x86asm.Reg); ok && isSegReg(r) {
			d := c.operand(args[0], 0)
			c.p(d.write("0"))
			return true
		}
		d := c.operand(args[0], 0)
		s := c.operand(args[1], d.bits)
		c.p(d.write(s.read()))
		return true
	case x86asm.MOVZX, x86asm.MOVSX, x86asm.MOVSXD:
		d := c.operand(args[0], 0)
		s := c.operand(args[1], 0)
		if in.Op == x86asm.MOVZX {
			c.p(d.write(s.read()))
		} else {
			c.p(d.write("(" + stype(d.bits) + ")(" + stype(s.bits) + ")" + s.read()))
		}
		return true
	case x86asm.LEA:
		d := c.operand(args[0], 0)
		m := args[1].(x86asm.Mem)
		m.Segment = 0
		c.p(d.write(effAddr(m, c.next, in.AddrSize)))
		return true
	case x86asm.XCHG:
		a := c.operand(args[0], 0)
		b := c.operand(args[1], a.bits)
		if !a.reg || !b.reg {
			m, r := a, b
			if a.reg {
				m, r = b, a
			}
			c.p(utype(m.bits), " old = __atomic_exchange_n((", utype(m.bits), " *)GPTR(", m.ea, "), ", r.read(), ", __ATOMIC_SEQ_CST);")
			c.p(r.write("old"))
			return true
		}
		c.p(utype(a.bits), " t = ", a.read(), ";")
		c.p(a.write(b.read()))
		c.p(b.write("t"))
		return true

	case x86asm.ADD, x86asm.SUB, x86asm.ADC, x86asm.SBB, x86asm.AND, x86asm.OR, x86asm.XOR, x86asm.CMP, x86asm.TEST:
		d := c.operand(args[0], 0)
		s := c.operand(args[1], d.bits)
		N := n(d.bits)
		T := utype(d.bits)
		if c.lockedMem(d) && in.Op != x86asm.CMP && in.Op != x86asm.TEST {
			c.lockedArith(d, s)
			return true
		}
		c.p(T, " a = ", d.read(), ", b = ", s.read(), ";")
		switch in.Op {
		case x86asm.ADD:
			c.p(T, " r = a + b; fl_add", N, "(ctx, a, b, r, 0);")
		case x86asm.ADC:
			c.p("u8 ci = ctx->cf; ", T, " r = a + b + ci; fl_add", N, "(ctx, a, b, r, ci);")
		case x86asm.SUB, x86asm.CMP:
			c.p(T, " r = a - b; fl_sub", N, "(ctx, a, b, r, 0);")
		case x86asm.SBB:
			c.p("u8 ci = ctx->cf; ", T, " r = a - b - ci; fl_sub", N, "(ctx, a, b, r, ci);")
		case x86asm.AND, x86asm.TEST:
			c.p(T, " r = a & b; fl_logic", N, "(ctx, r);")
		case x86asm.OR:
			c.p(T, " r = a | b; fl_logic", N, "(ctx, r);")
		case x86asm.XOR:
			c.p(T, " r = a ^ b; fl_logic", N, "(ctx, r);")
		}
		if in.Op != x86asm.CMP && in.Op != x86asm.TEST {
			c.p(d.write("r"))
		}
		return true
	case x86asm.INC, x86asm.DEC, x86asm.NEG, x86asm.NOT:
		d := c.operand(args[0], 0)
		N := n(d.bits)
		T := utype(d.bits)
		if c.lockedMem(d) {
			c.lockedUnary(d)
			return true
		}
		c.p(T, " a = ", d.read(), ";")
		switch in.Op {
		case x86asm.INC:
			c.p(T, " r = a + 1; fl_inc", N, "(ctx, a, r);")
		case x86asm.DEC:
			c.p(T, " r = a - 1; fl_dec", N, "(ctx, a, r);")
		case x86asm.NEG:
			c.p(T, " r = (", T, ")0 - a; fl_sub", N, "(ctx, 0, a, r, 0);")
		case x86asm.NOT:
			c.p(T, " r = ~a;")
		}
		c.p(d.write("r"))
		return true

	case x86asm.SHL, x86asm.SHR, x86asm.SAR, x86asm.ROL, x86asm.ROR:
		d := c.operand(args[0], 0)
		cnt := "1"
		if len(args) > 1 && args[1] != nil {
			cnt = c.operand(args[1], 8).read()
		}
		m := "31"
		if d.bits == 64 {
			m = "63"
		}
		name := map[x86asm.Op]string{x86asm.SHL: "shl", x86asm.SHR: "shr", x86asm.SAR: "sar", x86asm.ROL: "rol", x86asm.ROR: "ror"}[in.Op]
		c.p("unsigned k = (unsigned)(", cnt, ") & ", m, ";")
		c.p("if (k) { ", utype(d.bits), " r = op_", name, n(d.bits), "(ctx, ", d.read(), ", k); ", d.write("r"), " }")
		return true
	case x86asm.SHLD, x86asm.SHRD:
		d := c.operand(args[0], 0)
		s := c.operand(args[1], d.bits)
		cnt := c.operand(args[2], 8).read()
		N := d.bits
		m := "31"
		if N == 64 {
			m = "63"
		}
		T := utype(N)
		c.p("unsigned k = (unsigned)(", cnt, ") & ", m, ";")
		c.p("if (k) {")
		c.p(T, " a = ", d.read(), ", b = ", s.read(), ", r;")
		if in.Op == x86asm.SHLD {
			c.p("r = (", T, ")((a << k) | (k == ", n(N), " ? 0 : (u64)b >> (", n(N), " - k)));")
			c.p("ctx->cf = (u8)(((u64)a >> (", n(N), " - k)) & 1);")
		} else {
			c.p("r = (", T, ")((a >> k) | (k == ", n(N), " ? 0 : (u64)b << (", n(N), " - k)));")
			c.p("ctx->cf = (u8)(((u64)a >> (k - 1)) & 1);")
		}
		c.p("u8 cf = ctx->cf; fl_szp", n(N), "(ctx, r); ctx->cf = cf; ctx->of = (u8)(((r ^ a) >> ", n(N-1), ") & 1);")
		c.p(d.write("r"))
		c.p("}")
		return true

	case x86asm.IMUL:
		if len(args) < 2 || args[1] == nil {
			return c.mulDiv(true, false)
		}
		d := c.operand(args[0], 0)
		var a, b loc
		if len(args) > 2 && args[2] != nil {
			a = c.operand(args[1], d.bits)
			b = c.operand(args[2], d.bits)
		} else {
			a = d
			b = c.operand(args[1], d.bits)
		}
		N := d.bits
		wide := "s64"
		if N == 64 {
			wide = "s128"
		}
		c.p(wide, " w = (", wide, ")(", stype(N), ")", a.read(), " * (", wide, ")(", stype(N), ")", b.read(), ";")
		c.p(utype(N), " r = (", utype(N), ")w;")
		c.p("ctx->cf = ctx->of = (w != (", wide, ")(", stype(N), ")r); fl_szp", n(N), "(ctx, r);")
		c.p(d.write("r"))
		return true
	case x86asm.MUL:
		return c.mulDiv(false, false)
	case x86asm.DIV:
		return c.mulDiv(false, true)
	case x86asm.IDIV:
		return c.mulDiv(true, true)

	case x86asm.CBW:
		c.p("ctx->rax = (ctx->rax & ~0xffffULL) | (u16)(s16)(s8)ctx->rax;")
		return true
	case x86asm.CWDE:
		c.p("ctx->rax = (u32)(s32)(s16)ctx->rax;")
		return true
	case x86asm.CDQE:
		c.p("ctx->rax = (u64)(s64)(s32)ctx->rax;")
		return true
	case x86asm.CWD:
		c.p("ctx->rdx = (ctx->rdx & ~0xffffULL) | (u16)((s16)ctx->rax >> 15);")
		return true
	case x86asm.CDQ:
		c.p("ctx->rdx = (u32)((s32)ctx->rax >> 31);")
		return true
	case x86asm.CQO:
		c.p("ctx->rdx = (u64)((s64)ctx->rax >> 63);")
		return true

	case x86asm.BSWAP:
		d := c.operand(args[0], 0)
		if d.bits == 64 {
			c.p(d.write("__builtin_bswap64(" + d.read() + ")"))
		} else {
			c.p(d.write("__builtin_bswap32(" + d.read() + ")"))
		}
		return true
	case x86asm.BSF, x86asm.BSR, x86asm.TZCNT, x86asm.LZCNT, x86asm.POPCNT:
		d := c.operand(args[0], 0)
		s := c.operand(args[1], d.bits)
		N := n(d.bits)
		c.p("u64 s = ", s.read(), ";")
		switch in.Op {
		case x86asm.BSF:
			c.p("ctx->zf = s == 0; if (s) { ", d.write("__builtin_ctzll(s)"), " }")
		case x86asm.BSR:
			c.p("ctx->zf = s == 0; if (s) { ", d.write("63 - __builtin_clzll(s)"), " }")
		case x86asm.TZCNT:
			c.p("u64 r = s ? (u64)__builtin_ctzll(s) : ", N, "; ctx->cf = s == 0; ctx->zf = r == 0;")
			c.p(d.write("r"))
		case x86asm.LZCNT:
			c.p("u64 r = s ? (u64)(__builtin_clzll(s) - (64 - ", N, ")) : ", N, "; ctx->cf = s == 0; ctx->zf = r == 0;")
			c.p(d.write("r"))
		case x86asm.POPCNT:
			c.p("u64 r = (u64)__builtin_popcountll(s); ctx->zf = s == 0; ctx->cf = ctx->of = ctx->sf = ctx->pf = ctx->af = 0;")
			c.p(d.write("r"))
		}
		return true
	case x86asm.BT, x86asm.BTS, x86asm.BTR, x86asm.BTC:
		return c.bitTest()

	case x86asm.CMPXCHG:
		d := c.operand(args[0], 0)
		s := c.operand(args[1], d.bits)
		N := d.bits
		T := utype(N)
		acc := loc{reg: true, g: gpr{field: "ctx->rax", bits: N}, bits: N}
		if !d.reg {
			c.p(T, " exp = ", acc.read(), ", src = ", s.read(), ";")
			c.p(T, " cur = exp; u8 ok = __atomic_compare_exchange_n((", T, " *)GPTR(", d.ea, "), &cur, src, 0, __ATOMIC_SEQ_CST, __ATOMIC_SEQ_CST);")
			c.p(T, " r = exp - cur; fl_sub", n(N), "(ctx, exp, cur, r, 0);")
			c.p("if (!ok) { ", acc.write("cur"), " }")
			return true
		}
		c.p(T, " exp = ", acc.read(), ", cur = ", d.read(), ";")
		c.p(T, " r = exp - cur; fl_sub", n(N), "(ctx, exp, cur, r, 0);")
		c.p("if (exp == cur) { ", d.write(s.read()), " } else { ", acc.write("cur"), " }")
		return true
	case x86asm.XADD:
		d := c.operand(args[0], 0)
		s := c.operand(args[1], d.bits)
		N := d.bits
		T := utype(N)
		c.p(T, " b = ", s.read(), ";")
		if !d.reg {
			c.p(T, " a = __atomic_fetch_add((", T, " *)GPTR(", d.ea, "), b, __ATOMIC_SEQ_CST);")
		} else {
			c.p(T, " a = ", d.read(), ";")
		}
		c.p(T, " r = a + b; fl_add", n(N), "(ctx, a, b, r, 0);")
		c.p(s.write("a"))
		if d.reg {
			c.p(d.write("r"))
		}
		return true

	case x86asm.CLC:
		c.p("ctx->cf = 0;")
		return true
	case x86asm.STC:
		c.p("ctx->cf = 1;")
		return true
	case x86asm.CMC:
		c.p("ctx->cf ^= 1;")
		return true
	case x86asm.CLD:
		c.p("ctx->df = 0;")
		return true
	case x86asm.STD:
		c.p("ctx->df = 1;")
		return true
	case x86asm.RDTSC:
		c.p("u64 t = recomp_rdtsc_web(); ctx->rax = (u32)t; ctx->rdx = t >> 32;")
		return true
	case x86asm.CPUID:
		c.p("recomp_cpuid_web(ctx);")
		return true

	case x86asm.MOVSB, x86asm.MOVSW, x86asm.MOVSD, x86asm.MOVSQ, x86asm.STOSB, x86asm.STOSW, x86asm.STOSD, x86asm.STOSQ:
		return c.stringOp()
	}
	return false
}

func isSegReg(r x86asm.Reg) bool {
	return r == x86asm.CS || r == x86asm.DS || r == x86asm.ES || r == x86asm.SS || r == x86asm.FS || r == x86asm.GS
}

func (c *cx) lockedArith(d, s loc) {
	N := d.bits
	T := utype(N)
	ptr := "(" + T + " *)GPTR(" + d.ea + ")"
	c.p(T, " b = ", s.read(), ";")
	switch c.in.Op {
	case x86asm.ADD:
		c.p(T, " a = __atomic_fetch_add(", ptr, ", b, __ATOMIC_SEQ_CST); ", T, " r = a + b; fl_add", n(N), "(ctx, a, b, r, 0);")
	case x86asm.SUB:
		c.p(T, " a = __atomic_fetch_sub(", ptr, ", b, __ATOMIC_SEQ_CST); ", T, " r = a - b; fl_sub", n(N), "(ctx, a, b, r, 0);")
	case x86asm.AND:
		c.p(T, " a = __atomic_fetch_and(", ptr, ", b, __ATOMIC_SEQ_CST); ", T, " r = a & b; fl_logic", n(N), "(ctx, r);")
	case x86asm.OR:
		c.p(T, " a = __atomic_fetch_or(", ptr, ", b, __ATOMIC_SEQ_CST); ", T, " r = a | b; fl_logic", n(N), "(ctx, r);")
	case x86asm.XOR:
		c.p(T, " a = __atomic_fetch_xor(", ptr, ", b, __ATOMIC_SEQ_CST); ", T, " r = a ^ b; fl_logic", n(N), "(ctx, r);")
	case x86asm.ADC, x86asm.SBB:
		// No fetch-op exists with a carry in: a CAS loop.
		opc := "+"
		fl := "fl_add"
		if c.in.Op == x86asm.SBB {
			opc, fl = "-", "fl_sub"
		}
		c.p("u8 ci = ctx->cf; ", T, " a = *", ptr, ", r;")
		c.p("do { r = a ", opc, " b ", opc, " ci; } while (!__atomic_compare_exchange_n(", ptr, ", &a, r, 1, __ATOMIC_SEQ_CST, __ATOMIC_SEQ_CST));")
		c.p(fl, n(N), "(ctx, a, b, r, ci);")
	}
}

func (c *cx) lockedUnary(d loc) {
	N := d.bits
	T := utype(N)
	ptr := "(" + T + " *)GPTR(" + d.ea + ")"
	switch c.in.Op {
	case x86asm.INC:
		c.p(T, " a = __atomic_fetch_add(", ptr, ", 1, __ATOMIC_SEQ_CST); fl_inc", n(N), "(ctx, a, (", T, ")(a + 1));")
	case x86asm.DEC:
		c.p(T, " a = __atomic_fetch_sub(", ptr, ", 1, __ATOMIC_SEQ_CST); fl_dec", n(N), "(ctx, a, (", T, ")(a - 1));")
	case x86asm.NOT:
		c.p("__atomic_fetch_xor(", ptr, ", (", T, ")~(", T, ")0, __ATOMIC_SEQ_CST);")
	case x86asm.NEG:
		c.p(T, " a = *", ptr, ", r;")
		c.p("do { r = (", T, ")0 - a; } while (!__atomic_compare_exchange_n(", ptr, ", &a, r, 1, __ATOMIC_SEQ_CST, __ATOMIC_SEQ_CST));")
		c.p("fl_sub", n(N), "(ctx, 0, a, r, 0);")
	}
}

// mulDiv lifts the one-operand MUL/IMUL/DIV/IDIV forms (implicit rDX:rAX).
func (c *cx) mulDiv(signed, div bool) bool {
	s := c.operand(c.in.Args[0], 0)
	N := s.bits
	T := utype(N)
	S := stype(N)
	if N == 8 {
		if !div {
			if signed {
				c.p("s16 w = (s16)(s8)ctx->rax * (s16)(s8)", s.read(), "; ctx->rax = (ctx->rax & ~0xffffULL) | (u16)w;")
				c.p("ctx->cf = ctx->of = (w != (s16)(s8)w);")
			} else {
				c.p("u16 w = (u16)(u8)ctx->rax * (u16)", s.read(), "; ctx->rax = (ctx->rax & ~0xffffULL) | w;")
				c.p("ctx->cf = ctx->of = (w >> 8) != 0;")
			}
			return true
		}
		c.p("u8 d = ", s.read(), "; if (!d) { recomp_unsupported_instruction(", hex(c.pc), "ULL, 0, \"divide by zero\"); return; }")
		if signed {
			c.p("s16 a = (s16)ctx->rax; s16 q = a / (s8)d, r = a % (s8)d;")
		} else {
			c.p("u16 a = (u16)ctx->rax; u16 q = a / d, r = a % d;")
		}
		c.p("ctx->rax = (ctx->rax & ~0xffffULL) | ((u16)(u8)r << 8) | (u8)q;")
		return true
	}
	ax := loc{reg: true, g: gpr{field: "ctx->rax", bits: N}, bits: N}
	dx := loc{reg: true, g: gpr{field: "ctx->rdx", bits: N}, bits: N}
	W, WS := "u64", "s64"
	if N == 64 {
		W, WS = "u128", "s128"
	}
	if !div {
		if signed {
			c.p(WS, " w = (", WS, ")(", S, ")", ax.read(), " * (", WS, ")(", S, ")", s.read(), ";")
			c.p("ctx->cf = ctx->of = (w != (", WS, ")(", S, ")w);")
		} else {
			c.p(W, " w = (", W, ")", ax.read(), " * (", W, ")", s.read(), ";")
			c.p("ctx->cf = ctx->of = (w >> ", n(N), ") != 0;")
		}
		c.p(ax.write("(" + T + ")w"))
		c.p(dx.write("(" + T + ")((" + W + ")w >> " + n(N) + ")"))
		return true
	}
	c.p(T, " d = ", s.read(), "; if (!d) { recomp_unsupported_instruction(", hex(c.pc), "ULL, 0, \"divide by zero\"); return; }")
	c.p(W, " a = ((", W, ")", dx.read(), " << ", n(N), ") | ", ax.read(), ";")
	if signed {
		c.p(T, " q = (", T, ")((", WS, ")a / (", S, ")d), r = (", T, ")((", WS, ")a % (", S, ")d);")
	} else {
		c.p(T, " q = (", T, ")(a / d), r = (", T, ")(a % d);")
	}
	c.p(ax.write("q"))
	c.p(dx.write("r"))
	return true
}

func (c *cx) bitTest() bool {
	in := c.in
	N := in.DataSize
	if r, ok := in.Args[0].(x86asm.Reg); ok {
		if g, ok := gprOf(r); ok {
			N = g.bits
		}
	}
	var d loc
	off := c.operand(in.Args[1], N)
	if m, ok := in.Args[0].(x86asm.Mem); ok && !off.isImm {
		// Register bit offset into memory: the offset is signed and can leave the operand.
		d = loc{mem: m, bits: N}
		d.ea = "eab"
		c.p("s64 bo = (s64)(", stype(N), ")", off.read(), ";")
		c.p("u64 eab = ", effAddr(m, c.next, in.AddrSize), " + (u64)((bo >> ", n(log2(N)), ") * ", n(N/8), ");")
		c.p("unsigned bit = (unsigned)(bo & ", n(N-1), ");")
	} else {
		d = c.operand(in.Args[0], N)
		c.p("unsigned bit = (unsigned)(", off.read(), ") & ", n(N-1), ";")
	}
	T := utype(N)
	c.p(T, " a = ", d.read(), "; ctx->cf = (u8)((a >> bit) & 1);")
	switch in.Op {
	case x86asm.BTS:
		c.p(d.write("a | ((" + T + ")1 << bit)"))
	case x86asm.BTR:
		c.p(d.write("a & ~((" + T + ")1 << bit)"))
	case x86asm.BTC:
		c.p(d.write("a ^ ((" + T + ")1 << bit)"))
	}
	return true
}

func log2(v int) int {
	r := 0
	for v > 1 {
		v >>= 1
		r++
	}
	return r
}

// stringOp lifts MOVS/STOS with or without REP (DF honoured).
func (c *cx) stringOp() bool {
	in := c.in
	rep := false
	for _, p := range in.Prefix {
		if p == 0 {
			break
		}
		if p&0xff == x86asm.PrefixREP {
			rep = true
		}
	}
	var bits int
	switch in.Op {
	case x86asm.MOVSB, x86asm.STOSB:
		bits = 8
	case x86asm.MOVSW, x86asm.STOSW:
		bits = 16
	case x86asm.MOVSD, x86asm.STOSD:
		bits = 32
	default:
		bits = 64
	}
	step := n(bits / 8)
	mov := in.Op == x86asm.MOVSB || in.Op == x86asm.MOVSW || in.Op == x86asm.MOVSD || in.Op == x86asm.MOVSQ
	body := ""
	if mov {
		body = "ST" + n(bits) + "(ctx->rdi, LD" + n(bits) + "(ctx->rsi)); ctx->rsi += st; ctx->rdi += st;"
	} else {
		body = "ST" + n(bits) + "(ctx->rdi, ctx->rax); ctx->rdi += st;"
	}
	c.p("s64 st = ctx->df ? -", step, " : ", step, ";")
	if !rep {
		c.p(body)
		return true
	}
	if mov {
		c.p("if (!ctx->df && ctx->rcx && (ctx->rdi <= ctx->rsi || ctx->rdi >= ctx->rsi + ctx->rcx * ", step, ")) { u64 nb = ctx->rcx * ", step, "; memmove(GPTR(ctx->rdi), GPTR(ctx->rsi), nb); ctx->rsi += nb; ctx->rdi += nb; ctx->rcx = 0; }")
	} else if bits == 8 {
		c.p("if (!ctx->df && ctx->rcx) { memset(GPTR(ctx->rdi), (u8)ctx->rax, ctx->rcx); ctx->rdi += ctx->rcx; ctx->rcx = 0; }")
	}
	c.p("while (ctx->rcx) { ", body, " ctx->rcx--; }")
	return true
}
