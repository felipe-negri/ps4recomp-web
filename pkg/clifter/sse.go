package clifter

import (
	"golang.org/x/arch/x86/x86asm"
)

// vec resolves a 128-bit vector operand to a C lvalue of type xmm_reg_t. A memory operand is
// loaded into a temporary (v<k>); store writes it back.
type vec struct {
	expr string
	mem  bool
	ea   string
}

func (c *cx) vecSrc(arg x86asm.Arg, name string) vec {
	switch a := arg.(type) {
	case x86asm.Reg:
		if isXmm(a) {
			return vec{expr: xmmName(a)}
		}
		c.fail("vector register %v", a)
	case x86asm.Mem:
		ea := c.newEA(a)
		c.p("xmm_reg_t ", name, "; LD128(ctx, ", ea, ", &", name, ");")
		return vec{expr: name, mem: true, ea: ea}
	}
	c.fail("vector operand %v", arg)
	return vec{expr: "ctx->xmm[0]"}
}

// scalar64/32 read the low lane of a register or a 64/32-bit memory operand.
func (c *cx) scalarSrc(arg x86asm.Arg, bits int) string {
	switch a := arg.(type) {
	case x86asm.Reg:
		if isXmm(a) {
			if bits == 64 {
				return xmmName(a) + ".u64[0]"
			}
			return xmmName(a) + ".u32[0]"
		}
		if g, ok := gprOf(a); ok {
			return readGPR(g)
		}
	case x86asm.Mem:
		ea := c.newEA(a)
		return ldMacro(a, bits) + "(" + ea + ")"
	}
	c.fail("scalar operand %v", arg)
	return "0"
}

func (c *cx) liftSSE() bool {
	in := c.in
	args := in.Args
	switch in.Op {
	case x86asm.MOVAPS, x86asm.MOVUPS, x86asm.MOVDQA, x86asm.MOVDQU, x86asm.MOVAPD, x86asm.MOVUPD, x86asm.LDDQU,
		x86asm.MOVNTDQ, x86asm.MOVNTPS, x86asm.MOVNTPD:
		if m, ok := args[0].(x86asm.Mem); ok {
			s := c.vecSrc(args[1], "s")
			ea := c.newEA(m)
			c.p("ST128(ctx, ", ea, ", &", s.expr, ");")
			return true
		}
		s := c.vecSrc(args[1], "s")
		c.p(xmmName(args[0].(x86asm.Reg)), " = ", s.expr, ";")
		return true
	case x86asm.MOVD, x86asm.MOVQ:
		bits := 32
		if in.Op == x86asm.MOVQ {
			bits = 64
		}
		dr, dIsReg := args[0].(x86asm.Reg)
		if dIsReg && isXmm(dr) {
			if sr, ok := args[1].(x86asm.Reg); ok && isXmm(sr) {
				c.p("u64 v = ", xmmName(sr), ".u64[0]; ", xmmName(dr), ".u64[0] = v; ", xmmName(dr), ".u64[1] = 0;")
				return true
			}
			v := c.scalarSrc(args[1], bits)
			c.p("u64 v = (", utype(bits), ")", v, "; ", xmmName(dr), ".u64[0] = v; ", xmmName(dr), ".u64[1] = 0;")
			return true
		}
		// xmm -> r/m
		sr := args[1].(x86asm.Reg)
		d := c.operand(args[0], bits)
		if bits == 64 {
			c.p(d.write(xmmName(sr) + ".u64[0]"))
		} else {
			c.p(d.write(xmmName(sr) + ".u32[0]"))
		}
		return true
	case x86asm.MOVSD_XMM, x86asm.MOVSS:
		bits := 64
		lane := ".u64[0]"
		if in.Op == x86asm.MOVSS {
			bits, lane = 32, ".u32[0]"
		}
		if m, ok := args[0].(x86asm.Mem); ok {
			ea := c.newEA(m)
			c.p(stMacro(m, bits), "(", ea, ", ", xmmName(args[1].(x86asm.Reg)), lane, ");")
			return true
		}
		d := xmmName(args[0].(x86asm.Reg))
		if sr, ok := args[1].(x86asm.Reg); ok {
			c.p(d, lane, " = ", xmmName(sr), lane, ";")
			return true
		}
		v := c.scalarSrc(args[1], bits)
		c.p("xmm_reg_t t = {0}; t", lane, " = ", v, "; ", d, " = t;")
		return true
	case x86asm.MOVHPS, x86asm.MOVHPD, x86asm.MOVLPS, x86asm.MOVLPD:
		lane := "1"
		if in.Op == x86asm.MOVLPS || in.Op == x86asm.MOVLPD {
			lane = "0"
		}
		if m, ok := args[0].(x86asm.Mem); ok {
			ea := c.newEA(m)
			c.p("ST64(", ea, ", ", xmmName(args[1].(x86asm.Reg)), ".u64[", lane, "]);")
			return true
		}
		v := c.scalarSrc(args[1], 64)
		c.p(xmmName(args[0].(x86asm.Reg)), ".u64[", lane, "] = ", v, ";")
		return true
	case x86asm.MOVHLPS:
		c.p(xmmName(args[0].(x86asm.Reg)), ".u64[0] = ", xmmName(args[1].(x86asm.Reg)), ".u64[1];")
		return true
	case x86asm.MOVLHPS:
		c.p(xmmName(args[0].(x86asm.Reg)), ".u64[1] = ", xmmName(args[1].(x86asm.Reg)), ".u64[0];")
		return true

	case x86asm.PXOR, x86asm.XORPS, x86asm.XORPD, x86asm.POR, x86asm.ORPS, x86asm.ORPD,
		x86asm.PAND, x86asm.ANDPS, x86asm.ANDPD, x86asm.PANDN, x86asm.ANDNPS, x86asm.ANDNPD:
		d := xmmName(args[0].(x86asm.Reg))
		s := c.vecSrc(args[1], "s")
		var e string
		switch in.Op {
		case x86asm.PXOR, x86asm.XORPS, x86asm.XORPD:
			e = "%d.u64[i] ^ %s.u64[i]"
		case x86asm.POR, x86asm.ORPS, x86asm.ORPD:
			e = "%d.u64[i] | %s.u64[i]"
		case x86asm.PAND, x86asm.ANDPS, x86asm.ANDPD:
			e = "%d.u64[i] & %s.u64[i]"
		default:
			e = "~%d.u64[i] & %s.u64[i]"
		}
		c.p("for (int i = 0; i < 2; i++) ", d, ".u64[i] = ", sub(e, d, s.expr), ";")
		return true

	case x86asm.PCMPEQB, x86asm.PCMPEQW, x86asm.PCMPEQD, x86asm.PCMPEQQ, x86asm.PCMPGTB, x86asm.PCMPGTW, x86asm.PCMPGTD, x86asm.PCMPGTQ:
		d := xmmName(args[0].(x86asm.Reg))
		s := c.vecSrc(args[1], "s")
		lane, cnt := laneOf(in.Op)
		cmp := "=="
		ty := "u"
		if in.Op == x86asm.PCMPGTB || in.Op == x86asm.PCMPGTW || in.Op == x86asm.PCMPGTD || in.Op == x86asm.PCMPGTQ {
			cmp, ty = ">", "s"
		}
		c.p("for (int i = 0; i < ", n(cnt), "; i++) ", d, ".u", n(lane), "[i] = (", d, ".", ty, n(lane), "[i] ", cmp, " ", s.expr, ".", ty, n(lane), "[i]) ? (u", n(lane), ")~0ULL : 0;")
		return true
	case x86asm.PADDB, x86asm.PADDW, x86asm.PADDD, x86asm.PADDQ, x86asm.PSUBB, x86asm.PSUBW, x86asm.PSUBD, x86asm.PSUBQ:
		d := xmmName(args[0].(x86asm.Reg))
		s := c.vecSrc(args[1], "s")
		lane, cnt := laneOf(in.Op)
		o := "+"
		if in.Op == x86asm.PSUBB || in.Op == x86asm.PSUBW || in.Op == x86asm.PSUBD || in.Op == x86asm.PSUBQ {
			o = "-"
		}
		c.p("for (int i = 0; i < ", n(cnt), "; i++) ", d, ".u", n(lane), "[i] = (u", n(lane), ")(", d, ".u", n(lane), "[i] ", o, " ", s.expr, ".u", n(lane), "[i]);")
		return true
	case x86asm.PMULUDQ:
		d := xmmName(args[0].(x86asm.Reg))
		s := c.vecSrc(args[1], "s")
		c.p("for (int i = 0; i < 2; i++) ", d, ".u64[i] = (u64)", d, ".u32[2 * i] * ", s.expr, ".u32[2 * i];")
		return true
	case x86asm.PMOVMSKB:
		s := c.vecSrc(args[1], "s")
		d := c.operand(args[0], 0)
		c.p("u32 m = 0; for (int i = 0; i < 16; i++) m |= (u32)(", s.expr, ".u8[i] >> 7) << i;")
		c.p(d.write("m"))
		return true
	case x86asm.MOVMSKPS, x86asm.MOVMSKPD:
		s := c.vecSrc(args[1], "s")
		d := c.operand(args[0], 0)
		if in.Op == x86asm.MOVMSKPS {
			c.p("u32 m = 0; for (int i = 0; i < 4; i++) m |= (", s.expr, ".u32[i] >> 31) << i;")
		} else {
			c.p("u32 m = (u32)(", s.expr, ".u64[0] >> 63) | (u32)(", s.expr, ".u64[1] >> 63) << 1;")
		}
		c.p(d.write("m"))
		return true
	case x86asm.PSHUFD, x86asm.PSHUFLW, x86asm.PSHUFHW:
		d := xmmName(args[0].(x86asm.Reg))
		s := c.vecSrc(args[1], "s")
		k := uint8(args[2].(x86asm.Imm))
		fn := map[x86asm.Op]string{x86asm.PSHUFD: "cl_pshufd", x86asm.PSHUFLW: "cl_pshuflw", x86asm.PSHUFHW: "cl_pshufhw"}[in.Op]
		c.p(fn, "(&", d, ", &", s.expr, ", ", n(int(k)), ");")
		return true
	case x86asm.SHUFPS:
		d := xmmName(args[0].(x86asm.Reg))
		s := c.vecSrc(args[1], "s")
		k := int(uint8(args[2].(x86asm.Imm)))
		c.p("xmm_reg_t a = ", d, ", b = ", s.expr, ";")
		c.p(d, ".u32[0] = a.u32[", n(k&3), "]; ", d, ".u32[1] = a.u32[", n((k>>2)&3), "]; ", d, ".u32[2] = b.u32[", n((k>>4)&3), "]; ", d, ".u32[3] = b.u32[", n((k>>6)&3), "];")
		return true
	case x86asm.PUNPCKLBW, x86asm.PUNPCKLWD, x86asm.PUNPCKLDQ, x86asm.PUNPCKLQDQ, x86asm.PUNPCKHBW, x86asm.PUNPCKHWD,
		x86asm.PUNPCKHDQ, x86asm.PUNPCKHQDQ, x86asm.UNPCKLPS, x86asm.UNPCKLPD, x86asm.UNPCKHPS, x86asm.UNPCKHPD:
		d := xmmName(args[0].(x86asm.Reg))
		s := c.vecSrc(args[1], "s")
		lane, cnt := laneOf(in.Op)
		half := "0"
		switch in.Op {
		case x86asm.PUNPCKHBW, x86asm.PUNPCKHWD, x86asm.PUNPCKHDQ, x86asm.PUNPCKHQDQ, x86asm.UNPCKHPS, x86asm.UNPCKHPD:
			half = n(cnt / 2)
		}
		L := ".u" + n(lane)
		c.p("xmm_reg_t a = ", d, ", b = ", s.expr, ";")
		c.p("for (int i = 0; i < ", n(cnt/2), "; i++) { ", d, L, "[2 * i] = a", L, "[", half, " + i]; ", d, L, "[2 * i + 1] = b", L, "[", half, " + i]; }")
		return true
	case x86asm.PSLLW, x86asm.PSLLD, x86asm.PSLLQ, x86asm.PSRLW, x86asm.PSRLD, x86asm.PSRLQ, x86asm.PSRAW, x86asm.PSRAD:
		d := xmmName(args[0].(x86asm.Reg))
		var cnt string
		if v, ok := args[1].(x86asm.Imm); ok {
			cnt = n(int(uint8(v)))
		} else {
			cnt = c.vecSrc(args[1], "s").expr + ".u64[0]"
		}
		lane, num := laneOf(in.Op)
		L := n(lane)
		c.p("u64 k = ", cnt, ";")
		switch in.Op {
		case x86asm.PSLLW, x86asm.PSLLD, x86asm.PSLLQ:
			c.p("for (int i = 0; i < ", n(num), "; i++) ", d, ".u", L, "[i] = k >= ", L, " ? 0 : (u", L, ")(", d, ".u", L, "[i] << k);")
		case x86asm.PSRLW, x86asm.PSRLD, x86asm.PSRLQ:
			c.p("for (int i = 0; i < ", n(num), "; i++) ", d, ".u", L, "[i] = k >= ", L, " ? 0 : (u", L, ")(", d, ".u", L, "[i] >> k);")
		default:
			c.p("if (k > ", n(lane-1), ") k = ", n(lane-1), "; for (int i = 0; i < ", n(num), "; i++) ", d, ".s", L, "[i] = (s", L, ")(", d, ".s", L, "[i] >> k);")
		}
		return true
	case x86asm.PSLLDQ, x86asm.PSRLDQ:
		d := xmmName(args[0].(x86asm.Reg))
		k := int(uint8(args[1].(x86asm.Imm)))
		if k > 16 {
			k = 16
		}
		if in.Op == x86asm.PSLLDQ {
			c.p("u128 v = ", d, ".u128; ", d, ".u128 = ", n(k), " >= 16 ? 0 : v << ", n(k*8), ";")
		} else {
			c.p("u128 v = ", d, ".u128; ", d, ".u128 = ", n(k), " >= 16 ? 0 : v >> ", n(k*8), ";")
		}
		return true

	// Scalar floating point.
	case x86asm.ADDSD, x86asm.SUBSD, x86asm.MULSD, x86asm.DIVSD, x86asm.MINSD, x86asm.MAXSD,
		x86asm.ADDSS, x86asm.SUBSS, x86asm.MULSS, x86asm.DIVSS, x86asm.MINSS, x86asm.MAXSS, x86asm.SQRTSD, x86asm.SQRTSS:
		d := xmmName(args[0].(x86asm.Reg))
		dbl := in.Op == x86asm.ADDSD || in.Op == x86asm.SUBSD || in.Op == x86asm.MULSD || in.Op == x86asm.DIVSD ||
			in.Op == x86asm.MINSD || in.Op == x86asm.MAXSD || in.Op == x86asm.SQRTSD
		bits, F, L := 32, "float", ".f32[0]"
		conv := "cl_f32"
		if dbl {
			bits, F, L, conv = 64, "double", ".f64[0]", "cl_f64"
		}
		var src string
		if r, ok := args[1].(x86asm.Reg); ok {
			src = xmmName(r) + L
		} else {
			src = conv + "(" + c.scalarSrc(args[1], bits) + ")"
		}
		c.p(F, " a = ", d, L, ", b = ", src, ";")
		switch in.Op {
		case x86asm.ADDSD, x86asm.ADDSS:
			c.p(d, L, " = a + b;")
		case x86asm.SUBSD, x86asm.SUBSS:
			c.p(d, L, " = a - b;")
		case x86asm.MULSD, x86asm.MULSS:
			c.p(d, L, " = a * b;")
		case x86asm.DIVSD, x86asm.DIVSS:
			c.p(d, L, " = a / b;")
		case x86asm.MINSD, x86asm.MINSS: // x86: the second operand when either is NaN or both are zero
			c.p(d, L, " = a < b ? a : b;")
		case x86asm.MAXSD, x86asm.MAXSS:
			c.p(d, L, " = a > b ? a : b;")
		case x86asm.SQRTSD:
			c.p(d, L, " = __builtin_sqrt(b);")
		case x86asm.SQRTSS:
			c.p(d, L, " = __builtin_sqrtf(b);")
		}
		return true
	case x86asm.ADDPS, x86asm.SUBPS, x86asm.MULPS, x86asm.DIVPS, x86asm.ADDPD, x86asm.SUBPD, x86asm.MULPD, x86asm.DIVPD:
		d := xmmName(args[0].(x86asm.Reg))
		s := c.vecSrc(args[1], "s")
		L, cnt := ".f32", "4"
		if in.Op == x86asm.ADDPD || in.Op == x86asm.SUBPD || in.Op == x86asm.MULPD || in.Op == x86asm.DIVPD {
			L, cnt = ".f64", "2"
		}
		o := map[x86asm.Op]string{x86asm.ADDPS: "+", x86asm.ADDPD: "+", x86asm.SUBPS: "-", x86asm.SUBPD: "-",
			x86asm.MULPS: "*", x86asm.MULPD: "*", x86asm.DIVPS: "/", x86asm.DIVPD: "/"}[in.Op]
		c.p("for (int i = 0; i < ", cnt, "; i++) ", d, L, "[i] = ", d, L, "[i] ", o, " ", s.expr, L, "[i];")
		return true
	case x86asm.UCOMISD, x86asm.COMISD, x86asm.UCOMISS, x86asm.COMISS:
		a := xmmName(args[0].(x86asm.Reg))
		bits, L, conv := 64, ".f64[0]", "cl_f64"
		if in.Op == x86asm.UCOMISS || in.Op == x86asm.COMISS {
			bits, L, conv = 32, ".f32[0]", "cl_f32"
		}
		var b string
		if r, ok := args[1].(x86asm.Reg); ok {
			b = xmmName(r) + L
		} else {
			b = conv + "(" + c.scalarSrc(args[1], bits) + ")"
		}
		c.p("fpu_comi(ctx, ", a, L, ", ", b, ");")
		return true
	case x86asm.CVTSI2SD, x86asm.CVTSI2SS:
		d := xmmName(args[0].(x86asm.Reg))
		bits := in.DataSize
		if r, ok := args[1].(x86asm.Reg); ok {
			if g, ok := gprOf(r); ok {
				bits = g.bits
			}
		} else if in.MemBytes > 0 {
			bits = in.MemBytes * 8
		}
		v := c.scalarSrc(args[1], bits)
		if in.Op == x86asm.CVTSI2SD {
			c.p(d, ".f64[0] = (double)(", stype(bits), ")", v, ";")
		} else {
			c.p(d, ".f32[0] = (float)(", stype(bits), ")", v, ";")
		}
		return true
	case x86asm.CVTSS2SD:
		d := xmmName(args[0].(x86asm.Reg))
		var s string
		if r, ok := args[1].(x86asm.Reg); ok {
			s = xmmName(r) + ".f32[0]"
		} else {
			s = "cl_f32(" + c.scalarSrc(args[1], 32) + ")"
		}
		c.p(d, ".f64[0] = (double)", s, ";")
		return true
	case x86asm.CVTSD2SS:
		d := xmmName(args[0].(x86asm.Reg))
		var s string
		if r, ok := args[1].(x86asm.Reg); ok {
			s = xmmName(r) + ".f64[0]"
		} else {
			s = "cl_f64(" + c.scalarSrc(args[1], 64) + ")"
		}
		c.p(d, ".f32[0] = (float)", s, ";")
		return true
	case x86asm.CVTTSD2SI, x86asm.CVTSD2SI, x86asm.CVTTSS2SI, x86asm.CVTSS2SI:
		dst := c.operand(args[0], 0)
		dbl := in.Op == x86asm.CVTTSD2SI || in.Op == x86asm.CVTSD2SI
		bits, L, conv, f := 32, ".f32[0]", "cl_f32", "f32"
		if dbl {
			bits, L, conv, f = 64, ".f64[0]", "cl_f64", "f64"
		}
		var s string
		if r, ok := args[1].(x86asm.Reg); ok {
			s = xmmName(r) + L
		} else {
			s = conv + "(" + c.scalarSrc(args[1], bits) + ")"
		}
		t := "cvt"
		if in.Op == x86asm.CVTTSD2SI || in.Op == x86asm.CVTTSS2SI {
			t = "cvtt"
		}
		c.p(dst.write("x86_" + t + "_" + f + "_i" + n(dst.bits) + "(" + s + ")"))
		return true
	}
	return false
}

func sub(tmpl, d, s string) string {
	out := ""
	for i := 0; i < len(tmpl); i++ {
		if tmpl[i] == '%' && i+1 < len(tmpl) {
			switch tmpl[i+1] {
			case 'd':
				out += d
				i++
				continue
			case 's':
				out += s
				i++
				continue
			}
		}
		out += string(tmpl[i])
	}
	return out
}

// laneOf returns the lane width in bits and the lane count of a packed integer opcode.
func laneOf(op x86asm.Op) (int, int) {
	s := op.String()
	switch {
	case hasSuffix(s, "BW"):
		return 8, 16
	case hasSuffix(s, "WD"):
		return 16, 8
	case hasSuffix(s, "QDQ"):
		return 64, 2
	case hasSuffix(s, "DQ"), hasSuffix(s, "PS"):
		return 32, 4
	case hasSuffix(s, "Q"), hasSuffix(s, "PD"):
		return 64, 2
	case hasSuffix(s, "D"):
		return 32, 4
	case hasSuffix(s, "WD"), hasSuffix(s, "W"):
		return 16, 8
	}
	return 8, 16
}

func hasSuffix(s, suf string) bool { return len(s) >= len(suf) && s[len(s)-len(suf):] == suf }
