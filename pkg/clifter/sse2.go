package clifter

import (
	"golang.org/x/arch/x86/x86asm"
)

// liftSSE2 lifts the SSE4/AVX-era packed operations PS4 code uses (in their legacy form; avx.go
// routes the VEX forms here through a temporary destination).
func (c *cx) liftSSE2() bool {
	in := c.in
	args := in.Args
	dst := func() string { return xmmName(args[0].(x86asm.Reg)) }
	immArg := func(i int) int { return int(uint8(args[i].(x86asm.Imm))) }
	switch in.Op {
	case x86asm.MAXPS, x86asm.MINPS, x86asm.SQRTPS, x86asm.RCPPS, x86asm.RSQRTPS, x86asm.CVTDQ2PS, x86asm.CVTPS2DQ,
		x86asm.CVTTPS2DQ, x86asm.HADDPS, x86asm.ADDSUBPS, x86asm.MAXPD, x86asm.MINPD:
		d := dst()
		s := c.vecSrc(args[1], "s")
		c.p("xmm_reg_t a = ", d, ", b = ", s.expr, ";")
		switch in.Op {
		case x86asm.MAXPS:
			c.p("for (int i = 0; i < 4; i++) ", d, ".f32[i] = a.f32[i] > b.f32[i] ? a.f32[i] : b.f32[i];")
		case x86asm.MINPS:
			c.p("for (int i = 0; i < 4; i++) ", d, ".f32[i] = a.f32[i] < b.f32[i] ? a.f32[i] : b.f32[i];")
		case x86asm.MAXPD:
			c.p("for (int i = 0; i < 2; i++) ", d, ".f64[i] = a.f64[i] > b.f64[i] ? a.f64[i] : b.f64[i];")
		case x86asm.MINPD:
			c.p("for (int i = 0; i < 2; i++) ", d, ".f64[i] = a.f64[i] < b.f64[i] ? a.f64[i] : b.f64[i];")
		case x86asm.SQRTPS:
			c.p("for (int i = 0; i < 4; i++) ", d, ".f32[i] = __builtin_sqrtf(b.f32[i]);")
		case x86asm.RCPPS: // shortcut: exact 1/x, the hardware approximation has 12 bits
			c.p("for (int i = 0; i < 4; i++) ", d, ".f32[i] = 1.0f / b.f32[i];")
		case x86asm.RSQRTPS:
			c.p("for (int i = 0; i < 4; i++) ", d, ".f32[i] = 1.0f / __builtin_sqrtf(b.f32[i]);")
		case x86asm.CVTDQ2PS:
			c.p("for (int i = 0; i < 4; i++) ", d, ".f32[i] = (float)b.s32[i];")
		case x86asm.CVTPS2DQ:
			c.p("for (int i = 0; i < 4; i++) ", d, ".s32[i] = x86_cvt_f32_i32(b.f32[i]);")
		case x86asm.CVTTPS2DQ:
			c.p("for (int i = 0; i < 4; i++) ", d, ".s32[i] = x86_cvtt_f32_i32(b.f32[i]);")
		case x86asm.HADDPS:
			c.p(d, ".f32[0] = a.f32[0] + a.f32[1]; ", d, ".f32[1] = a.f32[2] + a.f32[3]; ", d, ".f32[2] = b.f32[0] + b.f32[1]; ", d, ".f32[3] = b.f32[2] + b.f32[3];")
		case x86asm.ADDSUBPS:
			c.p(d, ".f32[0] = a.f32[0] - b.f32[0]; ", d, ".f32[1] = a.f32[1] + b.f32[1]; ", d, ".f32[2] = a.f32[2] - b.f32[2]; ", d, ".f32[3] = a.f32[3] + b.f32[3];")
		}
		return true
	case x86asm.HADDPD:
		d := dst()
		s := c.vecSrc(args[1], "s")
		c.p("xmm_reg_t a = ", d, ", b = ", s.expr, "; ", d, ".f64[0] = a.f64[0] + a.f64[1]; ", d, ".f64[1] = b.f64[0] + b.f64[1];")
		return true
	case x86asm.CMPPS, x86asm.CMPPD:
		d := dst()
		s := c.vecSrc(args[1], "s")
		k := n(immArg(2))
		if in.Op == x86asm.CMPPS {
			c.p("xmm_reg_t a = ", d, ", b = ", s.expr, "; for (int i = 0; i < 4; i++) ", d, ".u32[i] = cl_cmpf(a.f32[i], b.f32[i], ", k, ") ? ~0u : 0;")
		} else {
			c.p("xmm_reg_t a = ", d, ", b = ", s.expr, "; for (int i = 0; i < 2; i++) ", d, ".u64[i] = cl_cmpf(a.f64[i], b.f64[i], ", k, ") ? ~0ULL : 0;")
		}
		return true
	case x86asm.CMPSS, x86asm.CMPSD_XMM:
		d := dst()
		k := n(immArg(2))
		if in.Op == x86asm.CMPSS {
			b := c.f32Src(args[1])
			c.p(d, ".u32[0] = cl_cmpf(", d, ".f32[0], ", b, ", ", k, ") ? ~0u : 0;")
		} else {
			b := c.f64Src(args[1])
			c.p(d, ".u64[0] = cl_cmpf(", d, ".f64[0], ", b, ", ", k, ") ? ~0ULL : 0;")
		}
		return true
	case x86asm.ROUNDSS, x86asm.ROUNDSD, x86asm.ROUNDPS:
		d := dst()
		k := n(immArg(2))
		switch in.Op {
		case x86asm.ROUNDSS:
			c.p(d, ".f32[0] = (float)cl_round(ctx, ", c.f32Src(args[1]), ", ", k, ");")
		case x86asm.ROUNDSD:
			c.p(d, ".f64[0] = cl_round(ctx, ", c.f64Src(args[1]), ", ", k, ");")
		default:
			s := c.vecSrc(args[1], "s")
			c.p("xmm_reg_t b = ", s.expr, "; for (int i = 0; i < 4; i++) ", d, ".f32[i] = (float)cl_round(ctx, b.f32[i], ", k, ");")
		}
		return true
	case x86asm.BLENDPS, x86asm.BLENDPD:
		d := dst()
		s := c.vecSrc(args[1], "s")
		k := n(immArg(2))
		if in.Op == x86asm.BLENDPS {
			c.p("xmm_reg_t b = ", s.expr, "; for (int i = 0; i < 4; i++) if ((", k, " >> i) & 1) ", d, ".u32[i] = b.u32[i];")
		} else {
			c.p("xmm_reg_t b = ", s.expr, "; for (int i = 0; i < 2; i++) if ((", k, " >> i) & 1) ", d, ".u64[i] = b.u64[i];")
		}
		return true
	case x86asm.BLENDVPS, x86asm.BLENDVPD, x86asm.PBLENDVB:
		// Legacy forms take the mask from XMM0; avx.go passes the VEX mask as a third operand.
		d := dst()
		s := c.vecSrc(args[1], "s")
		mask := "ctx->xmm[0]"
		if len(args) > 2 && args[2] != nil {
			if r, ok := args[2].(x86asm.Reg); ok && isXmm(r) {
				mask = xmmName(r)
			}
		}
		c.p("xmm_reg_t b = ", s.expr, ", m = ", mask, ";")
		switch in.Op {
		case x86asm.BLENDVPS:
			c.p("for (int i = 0; i < 4; i++) if (m.u32[i] >> 31) ", d, ".u32[i] = b.u32[i];")
		case x86asm.BLENDVPD:
			c.p("for (int i = 0; i < 2; i++) if (m.u64[i] >> 63) ", d, ".u64[i] = b.u64[i];")
		default:
			c.p("for (int i = 0; i < 16; i++) if (m.u8[i] >> 7) ", d, ".u8[i] = b.u8[i];")
		}
		return true
	case x86asm.INSERTPS:
		d := dst()
		k := immArg(2)
		var v string
		if r, ok := args[1].(x86asm.Reg); ok {
			v = xmmName(r) + ".u32[" + n((k>>6)&3) + "]"
		} else {
			v = c.scalarSrc(args[1], 32)
		}
		c.p("u32 v = ", v, "; ", d, ".u32[", n((k>>4)&3), "] = v;")
		if z := k & 15; z != 0 {
			c.p("for (int i = 0; i < 4; i++) if ((", n(z), " >> i) & 1) ", d, ".u32[i] = 0;")
		}
		return true
	case x86asm.EXTRACTPS, x86asm.PEXTRB, x86asm.PEXTRW, x86asm.PEXTRD, x86asm.PEXTRQ:
		src := xmmName(args[1].(x86asm.Reg))
		k := immArg(2)
		var v string
		bits := 32
		switch in.Op {
		case x86asm.EXTRACTPS, x86asm.PEXTRD:
			v = src + ".u32[" + n(k&3) + "]"
		case x86asm.PEXTRB:
			v, bits = src+".u8["+n(k&15)+"]", 8
		case x86asm.PEXTRW:
			v, bits = src+".u16["+n(k&7)+"]", 16
		case x86asm.PEXTRQ:
			v, bits = src+".u64["+n(k&1)+"]", 64
		}
		if _, isReg := args[0].(x86asm.Reg); isReg {
			// register destination: the value zero-extended into the 32/64-bit register
			d := c.operand(args[0], 0)
			c.p(d.write(v))
		} else {
			d := c.operand(args[0], bits)
			c.p(d.write(v))
		}
		return true
	case x86asm.PINSRB, x86asm.PINSRW, x86asm.PINSRD, x86asm.PINSRQ:
		d := dst()
		k := immArg(2)
		switch in.Op {
		case x86asm.PINSRB:
			c.p(d, ".u8[", n(k&15), "] = (u8)", c.scalarSrcN(args[1], 8), ";")
		case x86asm.PINSRW:
			c.p(d, ".u16[", n(k&7), "] = (u16)", c.scalarSrcN(args[1], 16), ";")
		case x86asm.PINSRD:
			c.p(d, ".u32[", n(k&3), "] = (u32)", c.scalarSrcN(args[1], 32), ";")
		default:
			c.p(d, ".u64[", n(k&1), "] = (u64)", c.scalarSrcN(args[1], 64), ";")
		}
		return true
	case x86asm.PTEST:
		a := xmmName(args[0].(x86asm.Reg))
		s := c.vecSrc(args[1], "s")
		c.p("xmm_reg_t b = ", s.expr, ";")
		c.p("ctx->zf = ((", a, ".u64[0] & b.u64[0]) | (", a, ".u64[1] & b.u64[1])) == 0;")
		c.p("ctx->cf = ((~", a, ".u64[0] & b.u64[0]) | (~", a, ".u64[1] & b.u64[1])) == 0;")
		c.p("ctx->of = ctx->sf = ctx->pf = ctx->af = 0;")
		return true
	case x86asm.PMULLD, x86asm.PMINSD, x86asm.PMAXSD, x86asm.PMINUD, x86asm.PMAXUD, x86asm.PABSD:
		d := dst()
		s := c.vecSrc(args[1], "s")
		c.p("xmm_reg_t a = ", d, ", b = ", s.expr, ";")
		switch in.Op {
		case x86asm.PMULLD:
			c.p("for (int i = 0; i < 4; i++) ", d, ".u32[i] = a.u32[i] * b.u32[i];")
		case x86asm.PMINSD:
			c.p("for (int i = 0; i < 4; i++) ", d, ".s32[i] = a.s32[i] < b.s32[i] ? a.s32[i] : b.s32[i];")
		case x86asm.PMAXSD:
			c.p("for (int i = 0; i < 4; i++) ", d, ".s32[i] = a.s32[i] > b.s32[i] ? a.s32[i] : b.s32[i];")
		case x86asm.PMINUD:
			c.p("for (int i = 0; i < 4; i++) ", d, ".u32[i] = a.u32[i] < b.u32[i] ? a.u32[i] : b.u32[i];")
		case x86asm.PMAXUD:
			c.p("for (int i = 0; i < 4; i++) ", d, ".u32[i] = a.u32[i] > b.u32[i] ? a.u32[i] : b.u32[i];")
		case x86asm.PABSD:
			c.p("for (int i = 0; i < 4; i++) ", d, ".u32[i] = b.s32[i] < 0 ? 0u - b.u32[i] : b.u32[i];")
		}
		return true
	case x86asm.MOVSHDUP, x86asm.MOVSLDUP, x86asm.MOVDDUP:
		d := dst()
		if in.Op == x86asm.MOVDDUP {
			v := c.scalarSrc(args[1], 64)
			c.p("u64 v = ", v, "; ", d, ".u64[0] = v; ", d, ".u64[1] = v;")
			return true
		}
		s := c.vecSrc(args[1], "s")
		o := "1"
		if in.Op == x86asm.MOVSLDUP {
			o = "0"
		}
		c.p("xmm_reg_t b = ", s.expr, "; for (int i = 0; i < 2; i++) { ", d, ".u32[2 * i] = b.u32[2 * i + ", o, "]; ", d, ".u32[2 * i + 1] = b.u32[2 * i + ", o, "]; }")
		return true
	}
	return false
}

// f32Src/f64Src: the low float/double of an XMM register or a memory operand.
func (c *cx) f32Src(arg x86asm.Arg) string {
	if r, ok := arg.(x86asm.Reg); ok && isXmm(r) {
		return xmmName(r) + ".f32[0]"
	}
	return "cl_f32(" + c.scalarSrc(arg, 32) + ")"
}

func (c *cx) f64Src(arg x86asm.Arg) string {
	if r, ok := arg.(x86asm.Reg); ok && isXmm(r) {
		return xmmName(r) + ".f64[0]"
	}
	return "cl_f64(" + c.scalarSrc(arg, 64) + ")"
}

// scalarSrcN reads a general register or memory operand of the given width.
func (c *cx) scalarSrcN(arg x86asm.Arg, bits int) string {
	if r, ok := arg.(x86asm.Reg); ok {
		if g, ok := gprOf(r); ok {
			return readGPR(g)
		}
	}
	return c.scalarSrc(arg, bits)
}
