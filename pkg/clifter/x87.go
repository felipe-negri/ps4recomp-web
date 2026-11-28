package clifter

import (
	"golang.org/x/arch/x86/x86asm"
)

// x87MemBytes is the memory operand size of an x87 instruction; the decoder leaves MemBytes 0
// for some forms, so it falls back to the opcode byte and the ModRM reg field.
func (c *cx) x87MemBytes() int {
	if c.in.MemBytes != 0 {
		return c.in.MemBytes
	}
	op := byte(c.in.Opcode >> 24)
	reg := byte(c.in.Opcode>>16) >> 3 & 7
	switch op {
	case 0xD8, 0xDA:
		return 4
	case 0xDC:
		return 8
	case 0xDE:
		return 2
	case 0xD9:
		if reg == 5 || reg == 7 {
			return 2
		}
		return 4
	case 0xDD:
		return 8
	case 0xDB:
		if reg == 5 || reg == 7 {
			return 10
		}
		return 4
	case 0xDF:
		switch reg {
		case 5, 7:
			return 8
		case 4, 6:
			return 10
		}
		return 2
	}
	return 0
}

func stIdx(r x86asm.Reg) string { return n(int(r - x86asm.F0)) }

// fpMem returns the C double read from a floating point memory operand (4, 8 or 10 bytes).
func (c *cx) fpMemRead(m x86asm.Mem) string {
	ea := c.newEA(m)
	switch c.x87MemBytes() {
	case 4:
		return "(double)cl_f32(LD32(" + ea + "))"
	case 8:
		return "cl_f64(LD64(" + ea + "))"
	case 10:
		return "fpu_ld_m80(ctx, " + ea + ")"
	}
	c.fail("x87 memory size %d", c.x87MemBytes())
	return "0"
}

func (c *cx) intMemRead(m x86asm.Mem) string {
	ea := c.newEA(m)
	switch c.x87MemBytes() {
	case 2:
		return "(double)(s16)LD16(" + ea + ")"
	case 4:
		return "(double)(s32)LD32(" + ea + ")"
	case 8:
		return "(double)(s64)LD64(" + ea + ")"
	}
	c.fail("x87 integer size %d", c.x87MemBytes())
	return "0"
}

func (c *cx) liftX87() bool {
	in := c.in
	args := in.Args
	argc := 0
	for _, a := range args {
		if a == nil {
			break
		}
		argc++
	}
	// Binary arithmetic: FADD/FSUB/FSUBR/FMUL/FDIV/FDIVR (+P, + integer forms).
	arith := map[x86asm.Op]string{
		x86asm.FADD: "a + b", x86asm.FADDP: "a + b", x86asm.FIADD: "a + b",
		x86asm.FSUB: "a - b", x86asm.FSUBP: "a - b", x86asm.FISUB: "a - b",
		x86asm.FSUBR: "b - a", x86asm.FSUBRP: "b - a", x86asm.FISUBR: "b - a",
		x86asm.FMUL: "a * b", x86asm.FMULP: "a * b", x86asm.FIMUL: "a * b",
		x86asm.FDIV: "a / b", x86asm.FDIVP: "a / b", x86asm.FIDIV: "a / b",
		x86asm.FDIVR: "b / a", x86asm.FDIVRP: "b / a", x86asm.FIDIVR: "b / a",
	}
	if e, ok := arith[in.Op]; ok {
		pop := in.Op == x86asm.FADDP || in.Op == x86asm.FSUBP || in.Op == x86asm.FSUBRP || in.Op == x86asm.FMULP ||
			in.Op == x86asm.FDIVP || in.Op == x86asm.FDIVRP
		isInt := in.Op == x86asm.FIADD || in.Op == x86asm.FISUB || in.Op == x86asm.FISUBR || in.Op == x86asm.FIMUL ||
			in.Op == x86asm.FIDIV || in.Op == x86asm.FIDIVR
		switch {
		case argc == 1:
			m, ok := args[0].(x86asm.Mem)
			if !ok {
				c.fail("x87 arith form")
				return true
			}
			src := c.fpMemRead
			if isInt {
				src = c.intMemRead
			}
			c.p("double a = FST(0), b = ", src(m), "; FST(0) = ", e, ";")
		case argc == 2:
			d, s := args[0].(x86asm.Reg), args[1].(x86asm.Reg)
			c.p("double a = FST(", stIdx(d), "), b = FST(", stIdx(s), "); FST(", stIdx(d), ") = ", e, ";")
		default: // FADDP with no operands = FADDP ST(1), ST(0)
			c.p("double a = FST(1), b = FST(0); FST(1) = ", e, ";")
		}
		if pop {
			c.p("fpu_pop(ctx);")
		}
		return true
	}

	switch in.Op {
	case x86asm.FLD:
		if r, ok := args[0].(x86asm.Reg); ok {
			c.p("double v = FST(", stIdx(r), "); fpu_push(ctx, v);")
		} else {
			c.p("double v = ", c.fpMemRead(args[0].(x86asm.Mem)), "; fpu_push(ctx, v);")
		}
		return true
	case x86asm.FILD:
		c.p("double v = ", c.intMemRead(args[0].(x86asm.Mem)), "; fpu_push(ctx, v);")
		return true
	case x86asm.FLDZ:
		c.p("fpu_push(ctx, 0.0);")
		return true
	case x86asm.FLD1:
		c.p("fpu_push(ctx, 1.0);")
		return true
	case x86asm.FLDL2E:
		c.p("fpu_push(ctx, 1.4426950408889634);")
		return true
	case x86asm.FLDLN2:
		c.p("fpu_push(ctx, 0.6931471805599453);")
		return true
	case x86asm.FLDPI:
		c.p("fpu_push(ctx, 3.141592653589793);")
		return true
	case x86asm.FST, x86asm.FSTP:
		pop := in.Op == x86asm.FSTP
		if r, ok := args[0].(x86asm.Reg); ok {
			c.p("FST(", stIdx(r), ") = FST(0);")
		} else {
			m := args[0].(x86asm.Mem)
			ea := c.newEA(m)
			switch c.x87MemBytes() {
			case 4:
				c.p("ST32(", ea, ", cl_u32f((float)FST(0)));")
			case 8:
				c.p("ST64(", ea, ", cl_u64f(FST(0)));")
			case 10:
				c.p("fpu_st_m80(ctx, ", ea, ", FST(0));")
			default:
				c.fail("fst size")
			}
		}
		if pop {
			c.p("fpu_pop(ctx);")
		}
		return true
	case x86asm.FIST, x86asm.FISTP, x86asm.FISTTP:
		m := args[0].(x86asm.Mem)
		ea := c.newEA(m)
		nb := c.x87MemBytes()
		v := "fpu_ist(ctx, FST(0), " + n(nb) + ")"
		if in.Op == x86asm.FISTTP {
			v = "(s64)__builtin_trunc(FST(0))"
		}
		c.p("s64 v = ", v, "; ST", n(nb*8), "(", ea, ", v);")
		if in.Op != x86asm.FIST {
			c.p("fpu_pop(ctx);")
		}
		return true
	case x86asm.FXCH:
		r := x86asm.F1
		if argc > 0 {
			if rr, ok := args[0].(x86asm.Reg); ok && isX87(rr) {
				r = rr
			}
			if argc > 1 {
				if rr, ok := args[1].(x86asm.Reg); ok && isX87(rr) && rr != x86asm.F0 {
					r = rr
				}
			}
		}
		c.p("double t = FST(0); FST(0) = FST(", stIdx(r), "); FST(", stIdx(r), ") = t;")
		return true
	case x86asm.FCHS:
		c.p("FST(0) = -FST(0);")
		return true
	case x86asm.FABS:
		c.p("FST(0) = __builtin_fabs(FST(0));")
		return true
	case x86asm.FSQRT:
		c.p("FST(0) = __builtin_sqrt(FST(0));")
		return true
	case x86asm.FRNDINT:
		c.p("FST(0) = fpu_round_cw(ctx->fpu_cw, FST(0));")
		return true
	case x86asm.FCOMI, x86asm.FCOMIP, x86asm.FUCOMI, x86asm.FUCOMIP:
		r := x86asm.F1
		if argc > 1 {
			r = args[1].(x86asm.Reg)
		}
		c.p("fpu_comi(ctx, FST(0), FST(", stIdx(r), "));")
		if in.Op == x86asm.FCOMIP || in.Op == x86asm.FUCOMIP {
			c.p("fpu_pop(ctx);")
		}
		return true
	case x86asm.FNSTCW:
		ea := c.newEA(args[0].(x86asm.Mem))
		c.p("ST16(", ea, ", ctx->fpu_cw);")
		return true
	case x86asm.FLDCW:
		ea := c.newEA(args[0].(x86asm.Mem))
		c.p("ctx->fpu_cw = LD16(", ea, ");")
		return true
	case x86asm.FNSTSW:
		sw := "(u16)((ctx->fpu_sw & ~0x3800) | ((ctx->fpu_top & 7) << 11))"
		if r, ok := args[0].(x86asm.Reg); ok {
			g, _ := gprOf(r)
			c.p(writeGPR(g, sw))
		} else {
			ea := c.newEA(args[0].(x86asm.Mem))
			c.p("ST16(", ea, ", ", sw, ");")
		}
		return true
	case x86asm.STMXCSR:
		ea := c.newEA(args[0].(x86asm.Mem))
		c.p("ST32(", ea, ", ctx->mxcsr);")
		return true
	case x86asm.LDMXCSR:
		ea := c.newEA(args[0].(x86asm.Mem))
		c.p("ctx->mxcsr = LD32(", ea, ");")
		return true
	}
	return false
}
