package emitter

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"ps4-recomp/pkg/clifter"
	"ps4-recomp/pkg/disasm"

	"golang.org/x/arch/x86/x86asm"
)

// codeExt is the extension of the generated code chunks.
func (e *AsmEmitter) codeExt() string {
	if e.C != nil {
		return ".c"
	}
	return ".s"
}

// writeCShimStub emits the C function that guest code calls for the shim bound at addr.
func writeCShimStub(w *bytes.Buffer, addr uint64, shim string) {
	fmt.Fprintf(w, "void %s(GuestContext *ctx);\nvoid fn_0x%x(GuestContext *ctx) { ctx->rip = 0x%xULL; %s(ctx); }\n", shim, addr, addr, shim)
}

// fallsThroughC reports whether execution can continue after inst (see fallsThrough in pkg/lifter).
func fallsThroughC(inst x86asm.Inst) bool {
	switch inst.Op {
	case x86asm.JMP, x86asm.RET, x86asm.LRET, x86asm.UD2, x86asm.HLT:
		return false
	case x86asm.INT:
		if v, ok := inst.Args[0].(x86asm.Imm); ok && v == 0x41 {
			return true
		}
		return false
	}
	return true
}

// EmitFnDecls writes fns.h: the prototype of every recompiled function, for the C chunks.
func (e *AsmEmitter) EmitFnDecls(path string, extra []uint64) error {
	var buf bytes.Buffer
	buf.WriteString("#pragma once\n#include \"recomp_c_lifter.h\"\n")
	seen := map[uint64]bool{}
	for _, list := range [][]uint64{e.functionAddrs(), extra} {
		for _, a := range list {
			if seen[a] {
				continue
			}
			seen[a] = true
			fmt.Fprintf(&buf, "void fn_0x%x(GuestContext *__restrict__ ctx);\n", a)
		}
	}
	return writeFileIfChanged(path, buf.Bytes())
}

func (e *AsmEmitter) emitSingleCChunk(d *disasm.Disassembler, path string, chunkIdx int, chunkAddrs []uint64, instBudget int) error {
	var sb strings.Builder
	if instBudget > 0 {
		sb.Grow(instBudget * 256)
	}
	fmt.Fprintf(&sb, "// Chunk %d (%d functions), C backend\n#include \"fns.h\"\n\n", chunkIdx, len(chunkAddrs))
	for _, addr := range chunkAddrs {
		if shim, ok := e.shimMap[addr]; ok {
			var b bytes.Buffer
			writeCShimStub(&b, addr, shim)
			sb.Write(b.Bytes())
			continue
		}
		fn, err := e.loadFunction(d, addr)
		if err != nil {
			return fmt.Errorf("0x%x: %w", addr, err)
		}
		if fn == nil {
			continue
		}
		e.emitCFunction(&sb, fn)
	}
	regFileName := strings.TrimSuffix(path, ".c") + "_reg.c"
	if err := e.emitChunkRegistration(regFileName, chunkIdx, chunkAddrs); err != nil {
		return err
	}
	return writeFileIfChanged(path, []byte(sb.String()))
}

func (e *AsmEmitter) emitCFunction(sb *strings.Builder, fn *disasm.Function) {
	fmt.Fprintf(sb, "void fn_0x%x(GuestContext *__restrict__ ctx) {\n", fn.EntryAddr)
	var order []uint64
	for _, a := range fn.BlockOrder {
		if b := fn.Blocks[a]; b != nil && len(b.Insts) > 0 {
			order = append(order, a)
		}
	}
	if len(order) == 0 || order[0] != fn.EntryAddr {
		sb.WriteString("    goto " + clifter.Label(fn.EntryAddr) + ";\n")
	}
	for bi, blockAddr := range order {
		block := fn.Blocks[blockAddr]
		sb.WriteString(clifter.Label(blockAddr) + ":;\n")
		var last disasm.Instruction
		for _, inst := range block.Insts {
			last = inst
			if err := e.C.Lift(sb, fn, inst); err != nil {
				text := strings.ReplaceAll(inst.Inst.String(), "\"", "'")
				fmt.Fprintf(sb, "    recomp_unsupported_instruction(0x%xULL, 0x%xULL, \"%s\"); return; // %v\n",
					inst.Address, fn.EntryAddr, text, err)
				e.cUnsupported(inst.Inst)
			}
		}
		if !fallsThroughC(last.Inst) {
			continue
		}
		next := block.EndAddr
		if bi+1 < len(order) && order[bi+1] == next {
			continue // the next block follows
		}
		switch {
		case fn.Blocks[next] != nil:
			sb.WriteString("    goto " + clifter.Label(next) + ";\n")
		case e.C.Known[next]:
			sb.WriteString("    " + clifter.FnName(next) + "(ctx); return;\n")
		default:
			sb.WriteString("    CL_DISPATCH(0x" + strconv.FormatUint(next, 16) + "ULL); return;\n")
		}
	}
	sb.WriteString("}\n\n")
}

// cUnsupported counts an instruction the C backend did not lift (CUnsupported).
func (e *AsmEmitter) cUnsupported(inst x86asm.Inst) {
	e.cMu.Lock()
	defer e.cMu.Unlock()
	if e.CUnsupported == nil {
		e.CUnsupported = map[string]int{}
	}
	e.CUnsupported[inst.Op.String()]++
}

// EmitWebMainRunner emits main.c for the web build: no host main loop thread split is needed,
// the guest runs on the Emscripten main thread (or a pthread, see -sPROXY_TO_PTHREAD).
func (e *AsmEmitter) EmitWebMainRunner(path string) error {
	entryAddr, entryName, err := e.ResolveEntryAddress()
	if err != nil {
		return err
	}
	// The page preloads the game folder at /app0; PS4_APP_DIR points the native debug build at
	// the folder on disk.
	vfsInitArg := "getenv(\"PS4_APP_DIR\")"
	if e.AppDir != "" {
		vfsInitArg = "(getenv(\"PS4_APP_DIR\") ? getenv(\"PS4_APP_DIR\") : \"/app0\")"
	}
	content := fmt.Sprintf(`#include "fns.h"
#include "ps4_vfs.h"
#include "ps4_sysmodule.h"

extern void recomp_init_dispatch_table(void);
extern void recomp_register_guest_modules(void);

int main(int argc, char **argv) {
    setvbuf(stdout, NULL, _IONBF, 0);
    setvbuf(stderr, NULL, _IONBF, 0);
    printf("[ps4-recomp] Initializing runtime (C backend, web)...\n");
    ps4_vfs_init(%s, true);
    recomp_init_dispatch_table();

    const char *prog_name = "/app0/eboot.bin";
    GuestContext *ctx = recomp_init_runtime_file("guest_image.bin", 0, prog_name);
    if (!ctx) {
        fprintf(stderr, "[ps4-recomp] Failed to allocate guest memory or load guest_image.bin\n");
        return 1;
    }
%s
    recomp_init_process_param(ctx, 0x%xULL);
    recomp_modules_start_preloaded(ctx);
    recomp_setup_entry_args(ctx, argc, argv, 0x%xULL);

    printf("[ps4-recomp] Executing %s (0x%x)...\n");
    fn_0x%x(ctx);

    printf("[ps4-recomp] Execution complete.\n");
    return 0;
}
`, vfsInitArg, tlsInitSource(e.elf.TLSModules), e.elf.ProcParamAddr, entryAddr, entryName, entryAddr, entryAddr)
	return writeFileIfChanged(path, []byte(content))
}

// EmitWebSources writes the C-backend-only files (fns.h) into outDir.
func (e *AsmEmitter) EmitWebSources(outDir string) error {
	return e.EmitFnDecls(filepath.Join(outDir, "fns.h"), nil)
}
