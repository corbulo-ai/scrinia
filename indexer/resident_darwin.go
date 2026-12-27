package indexer

/*
#include <mach/mach.h>

static kern_return_t resident(mach_task_basic_info_data_t *info) {
	mach_msg_type_number_t n = MACH_TASK_BASIC_INFO_COUNT;
	return task_info(mach_task_self(), MACH_TASK_BASIC_INFO, (task_info_t)info, &n);
}
*/
import "C"

// peakRSS asks the kernel for the process's peak resident set; 0 when unavailable.
func peakRSS() int64 {
	var info C.mach_task_basic_info_data_t
	if C.resident(&info) != C.KERN_SUCCESS {
		return 0
	}
	return int64(info.resident_size_max)
}

// rss asks the kernel for the process's resident set; 0 when unavailable.
func rss() int64 {
	var info C.mach_task_basic_info_data_t
	if C.resident(&info) != C.KERN_SUCCESS {
		return 0
	}
	return int64(info.resident_size)
}
