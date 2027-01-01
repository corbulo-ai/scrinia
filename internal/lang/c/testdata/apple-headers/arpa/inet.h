/* The form of Apple's arpa/inet.h that the C front end reads as the C library's (docs/languages.md); on CPATH this file stands
   before the system's own and includes it. The lines below state what Apple's xnu does, read in the files named. */
#ifndef SCRINIA_APPLE_HEADERS_ARPA_INET_H
#define SCRINIA_APPLE_HEADERS_ARPA_INET_H
#include_next <arpa/inet.h>
/* xnu libkern/libkern/_OSByteOrder.h, on a machine of little byte order: the swap of x is a conditional on __builtin_constant_p,
   and else a call of the inline _OSSwapInt16 or _OSSwapInt32 (libkern/arm/_OSByteOrder.h), which computes */
static inline __uint16_t _OSSwapInt16(__uint16_t data) { return (__uint16_t)((data << 8) | (data >> 8)); }
static inline __uint32_t _OSSwapInt32(__uint32_t data) {
	return (data << 24) | ((data & 0xff00) << 8) | ((data >> 8) & 0xff00) | (data >> 24);
}
#define __DARWIN_OSSwapConstInt16(x) ((__uint16_t)((((__uint16_t)(x) & 0xff00U) >> 8) | (((__uint16_t)(x) & 0x00ffU) << 8)))
#define __DARWIN_OSSwapConstInt32(x) ((__uint32_t)((((__uint32_t)(x) & 0xff000000U) >> 24) | (((__uint32_t)(x) & 0x00ff0000U) >> 8) | (((__uint32_t)(x) & 0x0000ff00U) << 8) | (((__uint32_t)(x) & 0x000000ffU) << 24)))
#define __DARWIN_OSSwapInt16(x) ((__uint16_t)(__builtin_constant_p(x) ? __DARWIN_OSSwapConstInt16(x) : _OSSwapInt16(x)))
#define __DARWIN_OSSwapInt32(x) (__builtin_constant_p(x) ? __DARWIN_OSSwapConstInt32(x) : _OSSwapInt32(x))
/* xnu bsd/sys/_endian.h: the four names are macros for the swaps */
#undef htons
#undef htonl
#undef ntohs
#undef ntohl
#define htons(x) __DARWIN_OSSwapInt16(x)
#define htonl(x) __DARWIN_OSSwapInt32(x)
#define ntohs(x) __DARWIN_OSSwapInt16(x)
#define ntohl(x) __DARWIN_OSSwapInt32(x)
#endif
