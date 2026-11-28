// Darwin QoS classes: no-ops in the web build.
#pragma once
typedef int qos_class_t;
#define QOS_CLASS_USER_INTERACTIVE 0x21
#define QOS_CLASS_USER_INITIATED 0x19
#define QOS_CLASS_DEFAULT 0x15
#define QOS_CLASS_UTILITY 0x11
#define QOS_CLASS_BACKGROUND 0x09
static inline int pthread_set_qos_class_self_np(qos_class_t c, int p) { (void)c; (void)p; return 0; }
