#ifndef UTIL_H
#define UTIL_H

struct ops {
	int (*read)(int fd);
	void (*close)(int fd);
};

int compare_ints(const void *a, const void *b);
void log_msg(const char *msg);
char *dup_name(const char *name), *upper(char *s);
extern int (*default_reader)(int fd);
static inline int square(int x) { return x * x; }

#endif
