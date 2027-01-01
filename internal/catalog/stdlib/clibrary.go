package stdlib

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// cLibrary are functions of ISO C, of POSIX and of the common C libraries, and what each may do beyond the program where no rule says that
// it does (internal/catalog/libc): nothing, for most. All that has C linkage and is not in the repository is named alike, the C library's
// functions and any other library's; one that is neither here nor has a rule may do anything.
//
// Among the byte swaps, _OSSwapInt16, _OSSwapInt32 and _OSSwapInt64 are the inline functions of Apple's libkern/_OSByteOrder.h that
// htons, htonl, ntohs and ntohl expand to there (xnu's sys/_endian.h: __DARWIN_OSSwapInt16(x) is a conditional on __builtin_constant_p,
// and else _OSSwapInt16(x)): a call of them is what a program's htons comes to on macOS.
var cLibrary = func() map[string][]model.LabelKind {
	out := map[string][]model.LabelKind{}
	add := func(reaches []model.LabelKind, names string) {
		for n := range set(names) {
			out[n] = reaches
		}
	}
	// a descriptor is of a file, a pipe or a socket, and the call does not say which
	add([]model.LabelKind{model.LabelNetwork, model.LabelFile}, `read write readv writev sendfile sendfile64 splice tee vmsplice ioctl aio_read
		aio_write aio_fsync lio_listio dprintf vdprintf`)
	add(files, `mmap mmap64 msync backtrace_symbols_fd tmpnam tempnam`) // of a file, or of memory alone
	add([]model.LabelKind{model.LabelStore, model.LabelNetwork, model.LabelFile, model.LabelProcExec}, `syscall`)
	add(nil, `
abs labs llabs imaxabs div ldiv lldiv ceil ceilf ceill floor floorf floorl round roundf roundl lround lroundf llround llroundf llroundl rint lrint llrint nearbyint
trunc truncf truncl fabs fabsf fabsl fmod fmodf fmodl remainder modf modff frexp frexpf ldexp ldexpf scalbn logb ilogb exp expf expl exp2 expm1 log logf
logl log2 log2f log2l log10 log10f log1p pow powf powl sqrt sqrtf sqrtl cbrt hypot sin sinf cos cosf tan tanf asin acos atan atanf atan2 atan2f sinh cosh
tanh asinh acosh atanh erf erfc tgamma lgamma fmax fmaxf fmin fminf fdim fma copysign nan nanf nextafter isnan isinf finite isinff isnanf isnanl
isinfl __isnan __isinf __isinff __isnanf __isnanl __isinfl __finite __fpclassify __fpclassifyf __fpclassifyl __signbit __signbitf __signbitl
isalnum isalpha isascii isblank iscntrl isdigit isgraph islower isprint ispunct isspace isupper isxdigit tolower toupper toascii isalpha_l isdigit_l
isspace_l tolower_l toupper_l __ctype_b_loc __ctype_tolower_loc __ctype_toupper_loc __ctype_get_mb_cur_max
strlen strnlen strcmp strncmp strcasecmp strncasecmp strcasecmp_l strncasecmp_l strcoll strxfrm strspn strcspn strsep strerror strerror_r strerror_l
__xpg_strerror_r strsignal memcmp bcmp memset memset_explicit explicit_bzero bzero swab ffs ffsl ffsll strverscmp strfry l64a a64l
strlwr strupr strrev wcslen wcscmp wcsncmp wcscpy wcsncpy wcscat wcschr wcsrchr wcsstr wcstol wcstoul wcstombs mbstowcs mbtowc wctomb mbrtowc wcrtomb
mbsrtowcs wcsrtombs mbsinit mbrlen mblen btowc wctob iswalpha iswdigit iswalnum iswspace iswupper iswlower iswpunct iswprint towlower towupper wmemcpy
wmemset wmemcmp wmemmove wcwidth wcswidth swprintf vswprintf
free cfree posix_memalign memalign valloc pvalloc malloc_usable_size malloc_size malloc_trim mallopt mallinfo mallinfo2 malloc_info alloca brk sbrk
mprotect munmap mremap madvise posix_madvise mlock munlock mlockall munlockall mincore mbind get_mempolicy set_mempolicy
qsort qsort_r bsearch lfind lsearch hsearch hcreate hdestroy tsearch tfind tdelete twalk insque remque
srand srandom srand48 seed48 initstate setstate strfromd strfromf strfroml ecvt fcvt gcvt
errno __errno_location __error ___errno __h_errno_location h_errno setlocale localeconv nl_langinfo newlocale uselocale freelocale duplocale gettext
dgettext dcgettext ngettext bindtextdomain textdomain bind_textdomain_codeset iconv iconv_open iconv_close
setjmp _setjmp sigsetjmp __sigsetjmp longjmp _longjmp siglongjmp raise kill killpg tgkill sigaction sigprocmask pthread_sigmask pthread_kill sigemptyset
sigfillset sigaddset sigdelset sigismember sigpending sigsuspend sigwait sigwaitinfo sigtimedwait sigqueue sigaltstack siginterrupt signalfd
backtrace backtrace_symbols
difftime mktime timegm timelocal localtime localtime_r gmtime gmtime_r asctime asctime_r ctime ctime_r strftime strptime tzset clock_settime settimeofday
adjtime alarm ualarm setitimer getitimer timer_create timer_settime timer_gettime timer_delete timerfd_create timerfd_settime timerfd_gettime
setenv unsetenv putenv clearenv getopt getopt_long getopt_long_only getsubopt
fcloseall fdopen fileno fileno_unlocked ferror ferror_unlocked feof feof_unlocked clearerr clearerr_unlocked rewind fseek fseeko fseeko64 ftell
ftello ftello64 fgetpos fsetpos ungetc setbuf setvbuf setlinebuf setbuffer flockfile ftrylockfile funlockfile fmemopen open_memstream ctermid isatty
ttyname ttyname_r tcgetattr tcsetattr tcflush tcdrain tcflow tcsendbreak tcgetpgrp tcsetpgrp cfgetispeed cfgetospeed cfsetispeed cfsetospeed cfmakeraw
close closefrom close_range dup dup2 dup3 pipe pipe2 fcntl fcntl64 lseek lseek64 posix_fadvise readahead eventfd eventfd_read eventfd_write memfd_create
closedir rewinddir seekdir telldir dirfd globfree umask alphasort versionsort fnmatch regcomp regexec regfree regerror wordfree
inotify_init inotify_init1 inotify_add_watch inotify_rm_watch
select pselect poll ppoll epoll_create epoll_create1 epoll_ctl epoll_wait epoll_pwait kqueue kevent port_create port_associate port_get port_getn
socket socketpair shutdown setsockopt getsockopt getsockname getpeername sockatmark freeaddrinfo gai_strerror hstrerror herror freeifaddrs if_indextoname
inet_addr inet_aton inet_ntoa inet_ntop inet_pton inet_network htonl htons ntohl ntohs htobe16 htobe32 htobe64 htole16 htole32 htole64 be16toh be32toh be64toh
le16toh le32toh le64toh __bswap_16 __bswap_32 __bswap_64 _OSSwapInt16 _OSSwapInt32 _OSSwapInt64 getservbyname getservbyport getprotobyname getprotobynumber
wait waitpid waitid wait3 wait4 setsid setpgid setpgrp getpgid getpgrp getsid setuid seteuid setreuid setresuid setgid setegid setregid setresgid setgroups
initgroups getgroups getresuid getresgid getpriority setpriority nice setrlimit setrlimit64 prlimit prlimit64 prctl personality sched_yield
sched_setaffinity sched_getaffinity sched_setscheduler sched_getscheduler sched_get_priority_max sched_get_priority_min sched_getcpu
__sched_cpucount __sched_cpualloc __sched_cpufree getcontext setcontext makecontext swapcontext
endpwent setpwent endgrent setgrent openlog closelog setlogmask
dlclose dlerror dlsym dladdr dl_iterate_phdr
pthread_self pthread_equal pthread_exit pthread_detach pthread_cancel pthread_testcancel pthread_setcancelstate pthread_setcanceltype pthread_once pthread_atfork
pthread_yield pthread_tryjoin_np pthread_timedjoin_np pthread_attr_init pthread_attr_destroy pthread_attr_setdetachstate pthread_attr_getdetachstate
pthread_attr_setstacksize pthread_attr_getstacksize pthread_attr_getstack pthread_attr_setstack pthread_attr_setscope pthread_attr_getguardsize
pthread_getattr_np pthread_getattr_default_np pthread_key_create pthread_key_delete pthread_getspecific pthread_setspecific pthread_mutex_init pthread_mutex_destroy
pthread_mutex_timedlock pthread_mutexattr_init pthread_mutexattr_destroy pthread_mutexattr_settype pthread_mutexattr_setpshared pthread_mutexattr_setrobust
pthread_cond_init pthread_cond_destroy pthread_cond_wait pthread_cond_timedwait pthread_cond_signal pthread_cond_broadcast pthread_condattr_init
pthread_condattr_destroy pthread_condattr_setclock pthread_rwlock_init pthread_rwlock_destroy pthread_rwlockattr_init pthread_rwlockattr_destroy
pthread_barrier_init pthread_barrier_wait pthread_barrier_destroy pthread_spin_init pthread_spin_destroy pthread_setname_np pthread_getname_np
pthread_set_name_np pthread_setaffinity_np pthread_getaffinity_np pthread_setschedparam pthread_getschedparam pthread_getcpuclockid pthread_threadid_np
sem_init sem_destroy sem_wait sem_trywait sem_timedwait sem_post sem_getvalue sem_close thrd_create thrd_join thrd_exit thrd_yield mtx_init mtx_lock mtx_unlock
mtx_destroy cnd_init cnd_wait cnd_signal cnd_broadcast cnd_destroy call_once tss_create tss_get tss_set
va_start va_end va_copy __rdtsc gettid __cmsg_nxthdr __libc_current_sigrtmin __libc_current_sigrtmax __pthread_register_cancel
__pthread_unregister_cancel __pthread_unwind_next __cxa_atexit __cxa_finalize __cxa_thread_atexit __cxa_demangle __stack_chk_fail __gcov_dump __gcov_reset`)
	return out
}()

// cBuiltins are how the names of what a compiler has built in begin: they compute, or call the C library's function of the same name.
var cBuiltins = []string{"__builtin_", "__sync_", "__atomic_", "__c11_atomic_", "_mm_", "_mm256_", "_mm512_", "__arm_", "vld1", "vst1"}

// inC is what the C function key, as the graph names it, may do beyond the program; false for one that is not known to be of the C library.
func inC(key string) ([]model.LabelKind, bool) {
	name, ok := strings.CutPrefix(key, "c.")
	if !ok {
		return nil, false
	}
	if reaches, ok := cLibrary[name]; ok {
		return reaches, true
	}
	for _, begin := range cBuiltins {
		if strings.HasPrefix(name, begin) {
			return nil, true
		}
	}
	return nil, false
}
