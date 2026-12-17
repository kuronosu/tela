//go:build darwin || linux

#include "go_asm.h"
#include "textflag.h"

// See ring in ring.go. AAPCS64: arguments in R0 to R5, result in R0; only R0
// to R15 and F0 and F1 are changed, so not R18, which is the system's, nor R27
// and R28, which Go's are but C's callees keep (no constant or offset here
// needs the assembler to use R27). LDAR and STLR are the loads and stores of
// Go's sync/atomic: they keep their order among them, and that of the copies
// before a store and after a load.

#define FIELD(name, reg) ADD $name, R0, reg

// COPY moves R13 values of 4 bytes from R11 to R12 and goes on after them.
#define COPY(loop, tail, end) \
loop: \
	CMP	$8, R13; \
	BLT	tail; \
	FLDPQ	(R11), (F0, F1); \
	FSTPQ	(F0, F1), (R12); \
	ADD	$32, R11; \
	ADD	$32, R12; \
	SUB	$8, R13; \
	B	loop; \
tail: \
	CBZ	R13, end; \
	MOVWU.P	4(R11), R14; \
	MOVW.P	R14, 4(R12); \
	SUB	$1, R13; \
	B	tail; \
end:

// OSStatus outputProc(ring *R0, flags *R1, AudioTimeStamp *R2, UInt32 bus R3,
//                     UInt32 frames R4, AudioBufferList *R5)
//
// R5 the place of the output, R6 the first frame to play, R7 how many.
TEXT outputProc<>(SB), NOSPLIT|NOFRAME, $0-0
	CBZ	R5, empty
	MOVD	16(R5), R5	// mBuffers[0].mData
	CBZ	R5, empty
	MOVWU	R4, R4
	MOVD	ZR, R7
	MOVD	ring_read(R0), R6	// this side's own
	FIELD(ring_run, R8)
	LDAR	(R8), R8
	CBZ	R8, chosen
	FIELD(ring_floor, R8)
	LDAR	(R8), R8	// before written: it is never after it
	FIELD(ring_written, R9)
	LDAR	(R9), R9
	CMP	R8, R6
	CSET	HI, R10		// samples of after the last flush have played
	CSEL	LO, R8, R6, R6
	SUB	R6, R9, R7
	CMP	R4, R7
	CSEL	HI, R4, R7, R7
	CMP	R4, R7
	BNE	lack
	MOVD	ZR, ring_inLack(R0)
	B	chosen
lack:
	CBZ	R10, chosen
	MOVD	ring_inLack(R0), R8
	CBNZ	R8, chosen
	MOVD	$1, R8
	MOVD	R8, ring_inLack(R0)
	MOVD	ring_lacks(R0), R8
	ADD	$1, R8
	FIELD(ring_lacks, R9)
	STLR	R8, (R9)

chosen:
	// Up to the end of the ring, then from its start.
	MOVD	ring_mask(R0), R8
	AND	R8, R6, R9	// the place of the first frame
	ADD	$1, R8
	SUB	R9, R8, R8	// frames up to the end
	CMP	R7, R8
	CSEL	HI, R7, R8, R8
	MOVD	ring_stride(R0), R10
	MOVD	ring_buf(R0), R11
	MUL	R10, R9
	ADD	R9<<2, R11
	MOVD	R5, R12
	MUL	R10, R8, R13
	COPY(first, firstTail, firstEnd)
	MOVD	ring_buf(R0), R11
	SUB	R8, R7, R13
	MUL	R10, R13
	COPY(second, secondTail, secondEnd)
	// Silence for the rest.
	SUB	R7, R4, R13
	MUL	R10, R13
zero:
	CBZ	R13, zeroed
	MOVW.P	ZR, 4(R12)
	SUB	$1, R13
	B	zero
zeroed:
	CBNZ	R7, log
	CBZ	R1, log
	MOVWU	(R1), R8
	ORR	$0x10, R8	// kAudioUnitRenderAction_OutputIsSilence
	MOVW	R8, (R1)

log:
	MOVD	ZR, R8
	CBZ	R2, timed
	MOVWU	56(R2), R9
	TBZ	$1, R9, timed	// kAudioTimeStampHostTimeValid
	MOVD	8(R2), R8
timed:
	MOVD	ring_seq(R0), R10
	FIELD(ring_seq, R9)
	ADD	$1, R10
	STLR	R10, (R9)
	FIELD(ring_frame, R9)
	STLR	R6, (R9)
	FIELD(ring_got, R9)
	STLR	R7, (R9)
	FIELD(ring_want, R9)
	STLR	R4, (R9)
	FIELD(ring_host, R9)
	STLR	R8, (R9)
	MOVD	ring_asked(R0), R8
	ADD	R4, R8
	FIELD(ring_asked, R9)
	STLR	R8, (R9)
	FIELD(ring_seq, R9)
	ADD	$1, R10
	STLR	R10, (R9)
	ADD	R7, R6
	FIELD(ring_read, R9)
	STLR	R6, (R9)	// after the samples were copied

	FIELD(ring_run, R8)
	LDAR	(R8), R8
	CBZ	R8, empty
	FIELD(ring_written, R8)
	LDAR	(R8), R8
	SUB	R6, R8
	FIELD(ring_low, R9)
	LDAR	(R9), R9
	CMP	R9, R8
	BHI	empty
	MOVD	ring_signal(R0), R8
	CBZ	R8, empty
	MOVD	ring_sem(R0), R0
	SUB	$16, RSP
	MOVD	R30, (RSP)
	BL	(R8)
	MOVD	(RSP), R30
	ADD	$16, RSP
empty:
	MOVD	ZR, R0
	RET

// OSStatus inputProc(ring *R0, flags *R1, AudioTimeStamp *R2, UInt32 bus R3,
//                    UInt32 frames R4, AudioBufferList *R5 = NULL)
//
// 0(RSP) the return address, 8 the ring, 16 the time, 24 frames.
TEXT inputProc<>(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU	R4, R4
	FIELD(ring_run, R8)
	LDAR	(R8), R8
	CBZ	R8, idle
	SUB	$32, RSP
	MOVD	R30, (RSP)
	MOVD	R0, 8(RSP)
	MOVD	R2, 16(RSP)
	MOVD	R4, 24(RSP)
	MOVD	ring_fits(R0), R8
	CMP	R8, R4
	BHI	large

	// AudioUnitRender(unit, flags, time, bus, frames, list). The unit may
	// have changed the list.
	MOVD	ring_stride(R0), R8
	MOVW	$1, R9
	MOVW	R9, (ring_list+bufferList_buffers)(R0)
	MOVW	R8, (ring_list+bufferList_channels)(R0)
	MUL	R4, R8
	LSL	$2, R8
	MOVW	R8, (ring_list+bufferList_bytes)(R0)
	MOVD	ring_scratch(R0), R8
	MOVD	R8, (ring_list+bufferList_data)(R0)
	FIELD(ring_list, R5)
	MOVD	ring_render(R0), R8
	MOVD	ring_unit(R0), R0
	BL	(R8)
	MOVD	R0, R8
	MOVD	8(RSP), R0
	MOVD	16(RSP), R2
	MOVD	24(RSP), R4
	CBNZW	R8, failed

	// R7 = how many fit: all, or none. R6 = where.
	MOVD	ring_written(R0), R6	// this side's own
	FIELD(ring_read, R8)
	LDAR	(R8), R8
	SUB	R8, R6, R8
	MOVD	ring_mask(R0), R7
	ADD	$1, R7
	SUB	R8, R7
	CMP	R4, R7
	BLO	full
	MOVD	R4, R7
	MOVD	ZR, ring_inLack(R0)
	B	copy
full:
	MOVD	ZR, R7
	MOVD	ring_inLack(R0), R8
	CBNZ	R8, copy
	MOVD	$1, R8
	MOVD	R8, ring_inLack(R0)
	MOVD	ring_lacks(R0), R8
	ADD	$1, R8
	FIELD(ring_lacks, R9)
	STLR	R8, (R9)

copy:
	MOVD	ring_mask(R0), R8
	AND	R8, R6, R9
	ADD	$1, R8
	SUB	R9, R8, R8
	CMP	R7, R8
	CSEL	HI, R7, R8, R8
	MOVD	ring_stride(R0), R10
	MOVD	ring_buf(R0), R12
	MUL	R10, R9
	ADD	R9<<2, R12
	MOVD	(ring_list+bufferList_data)(R0), R11
	MUL	R10, R8, R13
	COPY(first, firstTail, firstEnd)
	MOVD	ring_buf(R0), R12
	SUB	R8, R7, R13
	MUL	R10, R13
	COPY(second, secondTail, secondEnd)

	MOVD	ZR, R8
	CBZ	R2, timed
	MOVWU	56(R2), R9
	TBZ	$1, R9, timed	// kAudioTimeStampHostTimeValid
	MOVD	8(R2), R8
timed:
	MOVD	ring_seq(R0), R10
	FIELD(ring_seq, R9)
	ADD	$1, R10
	STLR	R10, (R9)
	FIELD(ring_frame, R9)
	STLR	R6, (R9)
	FIELD(ring_got, R9)
	STLR	R7, (R9)
	FIELD(ring_want, R9)
	STLR	R4, (R9)
	FIELD(ring_host, R9)
	STLR	R8, (R9)
	MOVD	ring_asked(R0), R8
	ADD	R4, R8
	FIELD(ring_asked, R9)
	STLR	R8, (R9)
	FIELD(ring_seq, R9)
	ADD	$1, R10
	STLR	R10, (R9)
	ADD	R7, R6
	FIELD(ring_written, R9)
	STLR	R6, (R9)	// after the samples were copied

	FIELD(ring_read, R8)
	LDAR	(R8), R8
	SUB	R8, R6
	FIELD(ring_low, R9)
	LDAR	(R9), R9
	CMP	R9, R6
	BLO	done
	MOVD	ring_signal(R0), R8
	CBZ	R8, done
	MOVD	ring_sem(R0), R0
	BL	(R8)
done:
	MOVD	(RSP), R30
	ADD	$32, RSP
idle:
	MOVD	ZR, R0
	RET

large:
	MOVW	$10874, R8	// kAudioUnitErr_TooManyFramesToProcess
	NEGW	R8, R8
failed:
	SXTW	R8, R8
	FIELD(ring_lastErr, R9)
	STLR	R8, (R9)
	MOVD	ring_errs(R0), R8
	ADD	$1, R8
	FIELD(ring_errs, R9)
	STLR	R8, (R9)
	B	done

GLOBL	·outputProcAddr(SB), RODATA, $8
DATA	·outputProcAddr(SB)/8, $outputProc<>(SB)
GLOBL	·inputProcAddr(SB), RODATA, $8
DATA	·inputProcAddr(SB)/8, $inputProc<>(SB)
