/* The form of Apple's string.h that the C front end reads as the C library's (docs/languages.md); on CPATH this file stands
   before the system's own and includes it. The lines below state what Apple's Libc does, read in the files named. */
#ifndef SCRINIA_APPLE_HEADERS_STRING_H
#define SCRINIA_APPLE_HEADERS_STRING_H
#include_next <string.h>
/* Libc include/secure/_common.h: with _FORTIFY_SOURCE (Libc include/_types.h defines it as 2 on by default) the level is 2,
   and the size of a destination is what __builtin_object_size says of it: at mode 0, or at a mode that is a conditional on
   the level, which clang keeps as it is written */
#ifndef _USE_FORTIFY_LEVEL
#define _USE_FORTIFY_LEVEL 2
#endif
#undef __darwin_obsz0
#undef __darwin_obsz
#define __darwin_obsz0(object) __builtin_object_size (object, 0)
#define __darwin_obsz(object) __builtin_object_size (object, _USE_FORTIFY_LEVEL > 1 ? 1 : 0)
/* Libc include/secure/_string.h: the copies and memset are the compiler's checked forms of themselves, each with the size of
   the destination after its own arguments */
#undef memcpy
#undef memmove
#undef memset
#undef strcpy
#undef strcat
#undef strncpy
#undef strncat
#define __memcpy_chk_func(dest, ...) __builtin___memcpy_chk (dest, __VA_ARGS__, __darwin_obsz0 (dest))
#define __memmove_chk_func(dest, ...) __builtin___memmove_chk (dest, __VA_ARGS__, __darwin_obsz0 (dest))
#define __memset_chk_func(dest, ...) __builtin___memset_chk (dest, __VA_ARGS__, __darwin_obsz0 (dest))
#define __strcpy_chk_func(dest, ...) __builtin___strcpy_chk (dest, __VA_ARGS__, __darwin_obsz (dest))
#define __strcat_chk_func(dest, ...) __builtin___strcat_chk (dest, __VA_ARGS__, __darwin_obsz (dest))
#define __strncpy_chk_func(dest, ...) __builtin___strncpy_chk (dest, __VA_ARGS__, __darwin_obsz (dest))
#define __strncat_chk_func(dest, ...) __builtin___strncat_chk (dest, __VA_ARGS__, __darwin_obsz (dest))
#define memcpy(...) __memcpy_chk_func (__VA_ARGS__)
#define memmove(...) __memmove_chk_func (__VA_ARGS__)
#define memset(...) __memset_chk_func (__VA_ARGS__)
#define strcpy(...) __strcpy_chk_func (__VA_ARGS__)
#define strcat(...) __strcat_chk_func (__VA_ARGS__)
#define strncpy(...) __strncpy_chk_func (__VA_ARGS__)
#define strncat(...) __strncat_chk_func (__VA_ARGS__)
#endif
