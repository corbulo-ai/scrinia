/* The form of Apple's stdio.h that the C front end reads as the C library's (docs/languages.md); on CPATH this file stands
   before the system's own and includes it. The lines below state what Apple's Libc does, read in the files named. */
#ifndef SCRINIA_APPLE_HEADERS_STDIO_H
#define SCRINIA_APPLE_HEADERS_STDIO_H
#include_next <stdio.h>
/* Libc include/_stdio.h: the standard streams are variables of the library's own, and C11 7.21.1's names are macros for them */
extern FILE *__stdinp, *__stdoutp, *__stderrp;
#undef stdin
#undef stdout
#undef stderr
#define stdin __stdinp
#define stdout __stdoutp
#define stderr __stderrp
/* Libc include/secure/_stdio.h, with _FORTIFY_SOURCE (Libc include/_types.h defines it as 2 on by default): sprintf and
   snprintf are the compiler's checked forms of themselves, with a flag and the size of the destination (secure/_common.h's
   __darwin_obsz: a conditional on the level, which clang keeps as it is written) before the format */
#undef sprintf
#undef snprintf
#undef __darwin_obsz
#ifndef _USE_FORTIFY_LEVEL
#define _USE_FORTIFY_LEVEL 2
#endif
#define __darwin_obsz(object) __builtin_object_size (object, _USE_FORTIFY_LEVEL > 1 ? 1 : 0)
#define sprintf(str, ...) __builtin___sprintf_chk (str, 0, __darwin_obsz(str), __VA_ARGS__)
#define snprintf(str, len, ...) __builtin___snprintf_chk (str, len, 0, __darwin_obsz(str), __VA_ARGS__)
#endif
