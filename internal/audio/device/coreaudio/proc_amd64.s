//go:build darwin || linux

#include "go_asm.h"
#include "textflag.h"

// See ring in ring.go. System V calling convention: arguments in DI, SI, DX,
// CX, R8 and R9, result in AX; only these, R10, R11 and X0 to X15 are changed,
// and the direction flag is clear. The memory model keeps the order of the
// stores and of the loads, so plain moves publish the samples.

// OSStatus outputProc(ring *DI, flags *SI, AudioTimeStamp *DX, UInt32 bus CX,
//                     UInt32 frames R8, AudioBufferList *R9)
//
// 0(SP) flags, 8(SP) the time, 16(SP) frames, 24(SP) the first frame.
TEXT outputProc<>(SB), NOSPLIT|NOFRAME, $0-0
	SUBQ	$40, SP		// and a stack aligned to 16 for the call
	TESTQ	R9, R9
	JZ	none
	MOVQ	16(R9), R11	// mBuffers[0].mData
	TESTQ	R11, R11
	JZ	none
	MOVL	R8, R8
	MOVQ	DI, R10
	MOVQ	SI, 0(SP)
	MOVQ	DX, 8(SP)
	MOVQ	R8, 16(SP)

	// AX = the first frame to play, R9 = how many.
	XORL	R9, R9
	MOVQ	ring_read(R10), AX
	CMPQ	ring_run(R10), $0
	JEQ	chosen
	MOVQ	ring_floor(R10), CX	// before written: it is never after it
	MOVQ	ring_written(R10), R9
	CMPQ	AX, CX
	SETHI	DL		// samples of after the last flush have played
	CMPQ	AX, CX
	CMOVQCS	CX, AX
	SUBQ	AX, R9
	CMPQ	R9, R8
	CMOVQHI	R8, R9
	CMPQ	R9, R8
	JNE	lack
	MOVQ	$0, ring_inLack(R10)
	JMP	chosen
lack:
	TESTB	DL, DL
	JZ	chosen
	CMPQ	ring_inLack(R10), $0
	JNE	chosen
	MOVQ	$1, ring_inLack(R10)
	INCQ	ring_lacks(R10)

chosen:
	MOVQ	AX, 24(SP)
	MOVQ	R11, DI
	// Up to the end of the ring, then from its start.
	MOVQ	ring_mask(R10), DX
	ANDQ	DX, AX		// the place of the first frame
	INCQ	DX
	SUBQ	AX, DX		// frames up to the end
	CMPQ	DX, R9
	CMOVQHI	R9, DX
	MOVQ	ring_stride(R10), R11
	IMULQ	R11, AX
	MOVQ	ring_buf(R10), SI
	LEAQ	(SI)(AX*4), SI
	MOVQ	DX, CX
	IMULQ	R11, CX
	REP; MOVSL
	MOVQ	ring_buf(R10), SI
	MOVQ	R9, CX
	SUBQ	DX, CX
	IMULQ	R11, CX
	REP; MOVSL
	// Silence for the rest.
	MOVQ	16(SP), CX
	SUBQ	R9, CX
	IMULQ	R11, CX
	XORL	AX, AX
	REP; STOSL
	TESTQ	R9, R9
	JNZ	log
	MOVQ	0(SP), SI
	TESTQ	SI, SI
	JZ	log
	ORL	$0x10, (SI)	// kAudioUnitRenderAction_OutputIsSilence

log:
	MOVQ	24(SP), AX
	MOVQ	8(SP), DX
	MOVQ	16(SP), R8
	XORL	CX, CX
	TESTQ	DX, DX
	JZ	timed
	TESTL	$2, 56(DX)	// kAudioTimeStampHostTimeValid
	JZ	timed
	MOVQ	8(DX), CX
timed:
	INCQ	ring_seq(R10)
	MOVQ	AX, ring_frame(R10)
	MOVQ	R9, ring_got(R10)
	MOVQ	R8, ring_want(R10)
	MOVQ	CX, ring_host(R10)
	ADDQ	R8, ring_asked(R10)
	INCQ	ring_seq(R10)
	ADDQ	R9, AX
	MOVQ	AX, ring_read(R10)	// after the samples were copied

	CMPQ	ring_run(R10), $0
	JEQ	none
	MOVQ	ring_written(R10), CX
	SUBQ	AX, CX
	CMPQ	CX, ring_low(R10)
	JHI	none
	MOVQ	ring_signal(R10), AX
	TESTQ	AX, AX
	JZ	none
	MOVQ	ring_sem(R10), DI
	CALL	AX
none:
	XORL	AX, AX
	ADDQ	$40, SP
	RET

// OSStatus inputProc(ring *DI, flags *SI, AudioTimeStamp *DX, UInt32 bus CX,
//                    UInt32 frames R8, AudioBufferList *R9 = NULL)
//
// 0(SP) the ring, 8(SP) the time, 16(SP) frames.
TEXT inputProc<>(SB), NOSPLIT|NOFRAME, $0-0
	SUBQ	$40, SP
	MOVL	R8, R8
	CMPQ	ring_run(DI), $0
	JEQ	done
	CMPQ	R8, ring_fits(DI)
	JHI	large
	MOVQ	DI, 0(SP)
	MOVQ	DX, 8(SP)
	MOVQ	R8, 16(SP)

	// AudioUnitRender(unit, flags, time, bus, frames, list). The unit may
	// have changed the list.
	MOVQ	ring_stride(DI), AX
	MOVL	$1, (ring_list+bufferList_buffers)(DI)
	MOVL	AX, (ring_list+bufferList_channels)(DI)
	IMULQ	R8, AX
	SHLQ	$2, AX
	MOVL	AX, (ring_list+bufferList_bytes)(DI)
	MOVQ	ring_scratch(DI), AX
	MOVQ	AX, (ring_list+bufferList_data)(DI)
	LEAQ	ring_list(DI), R9
	MOVQ	ring_render(DI), AX
	MOVQ	ring_unit(DI), DI
	CALL	AX
	MOVQ	0(SP), R10
	MOVQ	16(SP), R8
	TESTL	AX, AX
	JNZ	failed

	// R9 = how many fit: all, or none.
	MOVQ	ring_written(R10), AX
	MOVQ	AX, CX
	SUBQ	ring_read(R10), CX
	MOVQ	ring_mask(R10), R9
	INCQ	R9
	SUBQ	CX, R9
	CMPQ	R9, R8
	JCS	full
	MOVQ	R8, R9
	MOVQ	$0, ring_inLack(R10)
	JMP	copy
full:
	XORL	R9, R9
	CMPQ	ring_inLack(R10), $0
	JNE	copy
	MOVQ	$1, ring_inLack(R10)
	INCQ	ring_lacks(R10)

copy:
	MOVQ	ring_mask(R10), DX
	ANDQ	DX, AX
	INCQ	DX
	SUBQ	AX, DX
	CMPQ	DX, R9
	CMOVQHI	R9, DX
	MOVQ	ring_stride(R10), R11
	IMULQ	R11, AX
	MOVQ	ring_buf(R10), DI
	LEAQ	(DI)(AX*4), DI
	MOVQ	(ring_list+bufferList_data)(R10), SI
	MOVQ	DX, CX
	IMULQ	R11, CX
	REP; MOVSL
	MOVQ	ring_buf(R10), DI
	MOVQ	R9, CX
	SUBQ	DX, CX
	IMULQ	R11, CX
	REP; MOVSL

	MOVQ	8(SP), DX
	XORL	CX, CX
	TESTQ	DX, DX
	JZ	timed
	TESTL	$2, 56(DX)	// kAudioTimeStampHostTimeValid
	JZ	timed
	MOVQ	8(DX), CX
timed:
	MOVQ	ring_written(R10), AX
	INCQ	ring_seq(R10)
	MOVQ	AX, ring_frame(R10)
	MOVQ	R9, ring_got(R10)
	MOVQ	R8, ring_want(R10)
	MOVQ	CX, ring_host(R10)
	ADDQ	R8, ring_asked(R10)
	INCQ	ring_seq(R10)
	ADDQ	R9, AX
	MOVQ	AX, ring_written(R10)	// after the samples were copied

	SUBQ	ring_read(R10), AX
	CMPQ	AX, ring_low(R10)
	JCS	done
	MOVQ	ring_signal(R10), AX
	TESTQ	AX, AX
	JZ	done
	MOVQ	ring_sem(R10), DI
	CALL	AX
done:
	XORL	AX, AX
	ADDQ	$40, SP
	RET

large:
	MOVQ	DI, R10
	MOVL	$-10874, AX	// kAudioUnitErr_TooManyFramesToProcess
failed:
	MOVLQSX	AX, AX
	MOVQ	AX, ring_lastErr(R10)
	INCQ	ring_errs(R10)
	JMP	done

GLOBL	·outputProcAddr(SB), RODATA, $8
DATA	·outputProcAddr(SB)/8, $outputProc<>(SB)
GLOBL	·inputProcAddr(SB), RODATA, $8
DATA	·inputProcAddr(SB)/8, $inputProc<>(SB)
