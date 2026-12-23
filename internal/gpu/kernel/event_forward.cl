// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

#define WIDTH 24
#define WINDOW 16
#define HEADS 4
#define HEAD_WIDTH (WIDTH / HEADS)
#define HIDDEN 48
#define LANES 32

// Each lane owns its entire row, so x and out may be the same buffer.
static inline void layer_norm(__local const float *x, __local float *out,
                              __global const float *gain) {
    float mean = 0.0f;
    for (int i = 0; i < WIDTH; ++i)
        mean += x[i];
    mean /= WIDTH;
    float variance = 0.0f;
    for (int i = 0; i < WIDTH; ++i) {
        const float delta = x[i] - mean;
        variance += delta * delta;
    }
    const float inv = 1.0f / sqrt(variance / WIDTH + 1.0e-5f);
    for (int i = 0; i < WIDTH; ++i)
        out[i] = gain[i] * ((x[i] - mean) * inv) + gain[WIDTH + i];
}

// The serialized matrices use input rows and output columns. Adjacent
// lanes read adjacent columns for a fixed input feature.
static inline float project_column(__local const float *x, __global const float *w,
                                   int rows, int cols, int col, float y) {
    for (int i = 0; i < rows; ++i)
        y += x[i] * w[i * cols + col];
    return y;
}

__attribute__((reqd_work_group_size(LANES, 1, 1)))
__kernel void event_forward(__global const float *weights, int vocab,
                            __global const int *ids, int count,
                            __global float *logits) {
    const int lane = (int)get_local_id(0);
    const int last = (count - 1) * WIDTH;

    // Same order as transformer.unpack. Each norm bias follows its gain.
    __global const float *position = weights + vocab * WIDTH;
    __global const float *attention_norm = position + WINDOW * WIDTH;
    __global const float *w_query = attention_norm + 2 * WIDTH;
    __global const float *w_key = w_query + WIDTH * WIDTH;
    __global const float *w_value = w_key + WIDTH * WIDTH;
    __global const float *w_mix = w_value + WIDTH * WIDTH;
    __global const float *feed_norm = w_mix + WIDTH * WIDTH;
    __global const float *w_up = feed_norm + 2 * WIDTH;
    __global const float *b_up = w_up + WIDTH * HIDDEN;
    __global const float *w_down = b_up + HIDDEN;
    __global const float *b_down = w_down + HIDDEN * WIDTH;
    __global const float *output_norm = b_down + WIDTH;
    __global const float *w_output = output_norm + 2 * WIDTH;
    __global const float *b_output = w_output + WIDTH * vocab;

    __global const float *distance_bias = b_output + vocab;

    __local float input[WINDOW * WIDTH], keys[WINDOW * WIDTH], values[WINDOW * WIDTH];
    __local float query[WIDTH], context[WIDTH], residual[WIDTH];
    __local float attention[HEADS * WINDOW], hidden[HIDDEN];

    for (int i = lane; i < count * WIDTH; i += LANES) {
        const float x = weights[ids[i / WIDTH] * WIDTH + i % WIDTH] + position[i];
        input[i] = x;
        if (i >= last)
            residual[i - last] = x;
    }
    barrier(CLK_LOCAL_MEM_FENCE);
    if (lane < count)
        layer_norm(input + lane * WIDTH, input + lane * WIDTH, attention_norm);
    barrier(CLK_LOCAL_MEM_FENCE);

    // One causal block only needs the final query against all prefix keys.
    for (int i = lane; i < count * WIDTH; i += LANES) {
        const int col = i % WIDTH;
        __local const float *row = input + i - col;
        keys[i] = project_column(row, w_key, WIDTH, WIDTH, col, 0.0f);
        values[i] = project_column(row, w_value, WIDTH, WIDTH, col, 0.0f);
    }
    if (lane < WIDTH)
        query[lane] = project_column(input + last, w_query, WIDTH, WIDTH, lane, 0.0f);
    barrier(CLK_LOCAL_MEM_FENCE);

    for (int i = lane; i < HEADS * count; i += LANES) {
        const int start = (i / count) * HEAD_WIDTH;
        const int token = i % count;
        float score = 0.0f;
        for (int k = start; k < start + HEAD_WIDTH; ++k)
            score += query[k] * keys[token * WIDTH + k];
        attention[i] = score * (1.0f / sqrt((float)HEAD_WIDTH))
                     - distance_bias[i / count] * (float)(count - 1 - token);
    }
    barrier(CLK_LOCAL_MEM_FENCE);
    if (lane < HEADS) {
        __local float *p = attention + lane * count;
        float peak = p[0];
        for (int i = 1; i < count; ++i)
            peak = fmax(peak, p[i]);
        float sum = 0.0f;
        for (int i = 0; i < count; ++i) {
            p[i] = exp(p[i] - peak);
            sum += p[i];
        }
        for (int i = 0; i < count; ++i)
            p[i] /= sum;
    }
    barrier(CLK_LOCAL_MEM_FENCE);
    if (lane < WIDTH) {
        __local const float *p = attention + (lane / HEAD_WIDTH) * count;
        float weighted = 0.0f;
        for (int t = 0; t < count; ++t)
            weighted += p[t] * values[t * WIDTH + lane];
        context[lane] = weighted;
    }
    barrier(CLK_LOCAL_MEM_FENCE);
    if (lane < WIDTH)
        residual[lane] = project_column(context, w_mix, WIDTH, WIDTH, lane, residual[lane]);
    barrier(CLK_LOCAL_MEM_FENCE);

    // Reuse the now-dead embedding buffer for the two remaining norms.
    if (lane == 0)
        layer_norm(residual, input, feed_norm);
    barrier(CLK_LOCAL_MEM_FENCE);
    for (int i = lane; i < HIDDEN; i += LANES)
        hidden[i] = tanh(project_column(input, w_up, WIDTH, HIDDEN, i, b_up[i]));
    barrier(CLK_LOCAL_MEM_FENCE);
    if (lane < WIDTH)
        residual[lane] = project_column(hidden, w_down, HIDDEN, WIDTH, lane, residual[lane] + b_down[lane]);
    barrier(CLK_LOCAL_MEM_FENCE);
    if (lane == 0)
        layer_norm(residual, input, output_norm);
    barrier(CLK_LOCAL_MEM_FENCE);
    for (int i = lane; i < vocab; i += LANES)
        logits[i] = project_column(input, w_output, WIDTH, vocab, i, b_output[i]);
}
