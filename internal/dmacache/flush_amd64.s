//go:build linux

#include "textflag.h"

// func hasCLFLUSHOPT() bool
TEXT ·hasCLFLUSHOPT(SB), NOSPLIT, $0-1
	MOVB $0, ret+0(FP)
	XORL AX, AX
	CPUID
	CMPL AX, $7
	JLT  no
	MOVL $7, AX
	XORL CX, CX
	CPUID
	SHRL $23, BX
	ANDL $1, BX
	MOVB BX, ret+0(FP)
no:
	RET

// func flush(mem []byte)
TEXT ·flush(SB), NOSPLIT, $0-24
	MOVQ mem_base+0(FP), AX
	MOVQ mem_len+8(FP), CX
	ADDQ AX, CX
	ANDQ $~63, AX // the line of the first byte
	MFENCE
line:
	CLFLUSHOPT (AX)
	ADDQ $64, AX
	CMPQ AX, CX
	JCS  line
	MFENCE
	RET
