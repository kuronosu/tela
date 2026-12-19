//go:build darwin || linux

#include "go_asm.h"
#include "textflag.h"

// For the tests (proc.go).

// func call(fn uintptr, args *[6]uintptr) uintptr
TEXT ·call(SB), NOSPLIT, $16-24
	MOVQ	fn+0(FP), AX
	MOVQ	args+8(FP), R10
	MOVQ	0(R10), DI
	MOVQ	8(R10), SI
	MOVQ	16(R10), DX
	MOVQ	24(R10), CX
	MOVQ	32(R10), R8
	MOVQ	40(R10), R9
	MOVQ	SP, BX		// the callee keeps BX
	ANDQ	$~15, SP
	CALL	AX
	MOVQ	BX, SP
	MOVQ	AX, ret+16(FP)
	RET

// intptr_t fakeSignal(uint64_t *DI): what it returns, and the registers it
// changes, must not matter.
TEXT fakeSignal<>(SB), NOSPLIT|NOFRAME, $0-0
	TESTQ	$15, SP		// a call leaves it 8 bytes off
	JZ	misaligned
	INCQ	(DI)
misaligned:
	MOVQ	$-1, AX
	MOVQ	AX, CX
	MOVQ	AX, DX
	MOVQ	AX, SI
	MOVQ	AX, DI
	MOVQ	AX, R8
	MOVQ	AX, R9
	MOVQ	AX, R10
	MOVQ	AX, R11
	RET

// OSStatus fakeRender(fakeInput *DI, flags, time, bus CX, frames, list *R9)
TEXT fakeRender<>(SB), NOSPLIT|NOFRAME, $0-0
	INCQ	fakeInput_calls(DI)
	MOVL	CX, CX
	MOVQ	CX, fakeInput_bus(DI)
	MOVQ	fakeInput_status(DI), AX
	TESTQ	AX, AX
	JNZ	out
	MOVL	12(R9), CX
	SHRQ	$2, CX
	MOVQ	16(R9), R11
	MOVQ	fakeInput_next(DI), DX
loop:
	TESTQ	CX, CX
	JZ	stop
	INCQ	DX
	MOVL	DX, (R11)
	ADDQ	$4, R11
	DECQ	CX
	JMP	loop
stop:
	MOVQ	DX, fakeInput_next(DI)
out:
	MOVQ	$-1, CX
	MOVQ	CX, DX
	MOVQ	CX, SI
	MOVQ	CX, DI
	MOVQ	CX, R8
	MOVQ	CX, R9
	MOVQ	CX, R10
	MOVQ	CX, R11
	RET

GLOBL	·fakeSignalAddr(SB), RODATA, $8
DATA	·fakeSignalAddr(SB)/8, $fakeSignal<>(SB)
GLOBL	·fakeRenderAddr(SB), RODATA, $8
DATA	·fakeRenderAddr(SB)/8, $fakeRender<>(SB)
