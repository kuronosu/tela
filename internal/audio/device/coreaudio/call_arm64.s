//go:build darwin || linux

#include "go_asm.h"
#include "textflag.h"

// For the tests (proc.go).

// func call(fn uintptr, args *[6]uintptr) uintptr
TEXT ·call(SB), NOSPLIT, $16-24
	MOVD	fn+0(FP), R8
	MOVD	args+8(FP), R9
	LDP	0(R9), (R0, R1)
	LDP	16(R9), (R2, R3)
	LDP	32(R9), (R4, R5)
	BL	(R8)
	MOVD	R0, ret+16(FP)
	RET

// CLOBBER changes every register that a C function may.
#define CLOBBER \
	MOVD	$-1, R1; \
	MOVD	R1, R2; \
	MOVD	R1, R3; \
	MOVD	R1, R4; \
	MOVD	R1, R5; \
	MOVD	R1, R6; \
	MOVD	R1, R7; \
	MOVD	R1, R8; \
	MOVD	R1, R9; \
	MOVD	R1, R10; \
	MOVD	R1, R11; \
	MOVD	R1, R12; \
	MOVD	R1, R13; \
	MOVD	R1, R14; \
	MOVD	R1, R15; \
	MOVD	R1, R16; \
	MOVD	R1, R17

// intptr_t fakeSignal(uint64_t *R0): what it returns, and the registers it
// changes, must not matter.
TEXT fakeSignal<>(SB), NOSPLIT|NOFRAME, $0-0
	MOVD	(R0), R1
	ADD	$1, R1
	MOVD	R1, (R0)
	CLOBBER
	MOVD	R1, R0
	RET

// OSStatus fakeRender(fakeInput *R0, flags, time, bus R3, frames, list *R5)
TEXT fakeRender<>(SB), NOSPLIT|NOFRAME, $0-0
	MOVD	fakeInput_calls(R0), R9
	ADD	$1, R9
	MOVD	R9, fakeInput_calls(R0)
	MOVWU	R3, R3
	MOVD	R3, fakeInput_bus(R0)
	MOVD	fakeInput_status(R0), R9
	CBNZ	R9, out
	MOVWU	12(R5), R10
	LSR	$2, R10
	MOVD	16(R5), R11
	MOVD	fakeInput_next(R0), R12
loop:
	CBZ	R10, stop
	ADD	$1, R12
	MOVW.P	R12, 4(R11)
	SUB	$1, R10
	B	loop
stop:
	MOVD	R12, fakeInput_next(R0)
out:
	MOVD	R9, R0
	CLOBBER
	RET

GLOBL	·fakeSignalAddr(SB), RODATA, $8
DATA	·fakeSignalAddr(SB)/8, $fakeSignal<>(SB)
GLOBL	·fakeRenderAddr(SB), RODATA, $8
DATA	·fakeRenderAddr(SB)/8, $fakeRender<>(SB)
