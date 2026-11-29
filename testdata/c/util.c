#include <stdio.h>
#include <string.h>
#include "util.h"

/* clamp is static here and in main.c: two different functions. */
static int clamp(int x)
{
	return x > 100 ? 100 : x;
}

int compare_ints(const void *a, const void *b)
{
	return clamp(*(const int *)a) - clamp(*(const int *)b);
}

void log_msg(const char *msg)
{
	printf("%s\n", msg);
}

char *dup_name(const char *name)
{
	return strdup(name);
}
