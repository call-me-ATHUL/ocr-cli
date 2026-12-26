#include <linux/types.h>
#include <linux/bpf.h>
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>

struct {
	__uint(type, BPF_MAP_TYPE_HASH);
	__uint(max_entries, 4096);
	__type(key, __u32);
	__type(value, __u32);
} syscount SEC(".maps");

SEC("tracepoint/raw_syscalls/sys_enter")
int trace_sys_enter(void *ctx)
{
	__u32 pid = (__u32)bpf_get_current_pid_tgid();
	__u32 *count = bpf_map_lookup_elem(&syscount, &pid);
	__u32 one = 1;
	if (count)
		__sync_fetch_and_add(count, 1);
	else
		bpf_map_update_elem(&syscount, &pid, &one, BPF_ANY);
	return 0;
}

char LICENSE[] SEC("license") = "GPL";
