// SPDX-License-Identifier: GPL-3.0-or-later
#include <stdint.h>
#include <stddef.h>
void start_encoder(void);
// Input in groups of four, output capacity frames + 64. Single stream per process.
size_t encode_stereo(int32_t (*input)[2], int frames, uint8_t *out, int last);
