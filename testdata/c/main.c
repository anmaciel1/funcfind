#include <stdlib.h>
#include "util.h"

/* Calls inside a macro body are invisible to a parser: log_msg is missed here. */
#define LOG(m) log_msg(m)

static int clamp(int x)
{
	return x < 0 ? 0 : x;
}

static int file_read(int fd) { return clamp(fd); }
static void file_close(int fd) { (void)fd; }

static struct ops file_ops = {
	.read = file_read,
	.close = file_close,
};

static int factorial(int n)
{
	return n <= 1 ? 1 : n * factorial(n - 1);
}

typedef int (*cmp_fn)(const void *, const void *);

static cmp_fn pick_compare(void)
{
	return &compare_ints;
}

int main(void)
{
	int nums[] = {3, 1, 2};
	int (*fn)(int) = factorial;
	cmp_fn cmp;

	cmp = pick_compare();
	if (fn != factorial)
		return 1;
	qsort(nums, 3, sizeof(int), compare_ints);
	LOG("sorted");
	log_msg("done");
	return file_ops.read(fn(3)) + cmp(&nums[0], &nums[1]) + square(2);
}
