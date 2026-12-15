#include "oniguruma.h"
#include <stdlib.h>
#include <stdint.h>
#include <string.h>

static char g_last_error[256];
static int  g_last_error_len;

/* Searches that reached onig_search, for tests of the result cache. */
static unsigned int g_search_count;

/*
 * A compiled pattern with the result of its last search, as in vscode-oniguruma:
 * a result is reused for the same text and the same search options from any later
 * start position, when it is a no-match or a match that does not start before
 * that position.
 *
 * A pattern is compiled once per instance and shared by every scanner that lists
 * it, so a result found through one scanner is reused through the next.
 */
typedef struct {
    OnigRegex regex;
    OnigRegion *region;
    uint64_t str_id;   /* text of the cached search; 0 = nothing cached */
    int pos;           /* start position of the cached search */
    int options;       /* search options of the cached search, masked by anchor_bits */
    int anchor_bits;   /* the search options that can change this pattern's result */
    char has_g_anchor;
    char matched;
} OnigPattern;

/* An ordered list of patterns. The scanner does not own them. */
typedef struct {
    OnigPattern **patterns;
    int count;
} OnigScanner;

/* Reports whether the pattern source contains a backslash followed by letter. */
static int has_anchor(const char *p, int len, char letter) {
    for (int i = 0; i + 1 < len; i++) {
        if (p[i] == '\\' && p[i + 1] == letter) return 1;
    }
    return 0;
}

int onig_scanner_init(void) {
    OnigEncoding encs[] = { ONIG_ENCODING_UTF8 };
    int r = onig_initialize(encs, 1);
    if (r != ONIG_NORMAL) return r;
    onig_set_match_stack_limit_size(100000);
    g_last_error[0] = '\0';
    g_last_error_len = 0;
    return 0;
}

static void set_last_error(int code, OnigErrorInfo *einfo) {
    UChar buf[ONIG_MAX_ERROR_MESSAGE_LEN];
    int len = onig_error_code_to_str(buf, code, einfo);
    if (len > (int)sizeof(g_last_error) - 1)
        len = (int)sizeof(g_last_error) - 1;
    memcpy(g_last_error, buf, len);
    g_last_error[len] = '\0';
    g_last_error_len = len;
}

/*
 * Compiles one pattern. Returns its handle, or 0 on failure (the reason is in
 * get_last_onig_error). A pattern lives as long as the instance.
 */
uintptr_t onig_pattern_new(const char *source, int length) {
    OnigPattern *pat = (OnigPattern *)calloc(1, sizeof(OnigPattern));
    if (!pat) return 0;

    OnigErrorInfo einfo;
    int r = onig_new(
        &pat->regex,
        (const UChar *)source,
        (const UChar *)(source + length),
        ONIG_OPTION_CAPTURE_GROUP,
        ONIG_ENCODING_UTF8,
        ONIG_SYNTAX_DEFAULT,
        &einfo
    );
    if (r != ONIG_NORMAL) {
        set_last_error(r, &einfo);
        free(pat);
        return 0;
    }
    pat->region = onig_region_new();
    if (!pat->region) {
        onig_free(pat->regex);
        free(pat);
        return 0;
    }
    /* \A reacts to NOT_BEGIN_STRING and \G to NOT_BEGIN_POSITION; a pattern
       without the anchor gives the same result with or without the option. */
    pat->has_g_anchor = (char)has_anchor(source, length, 'G');
    if (has_anchor(source, length, 'A')) pat->anchor_bits |= ONIG_OPTION_NOT_BEGIN_STRING;
    if (pat->has_g_anchor) pat->anchor_bits |= ONIG_OPTION_NOT_BEGIN_POSITION;
    return (uintptr_t)pat;
}

/* Builds a scanner over count pattern handles, in order. Returns 0 on failure. */
uintptr_t create_onig_scanner(const uintptr_t *patterns, int count) {
    OnigScanner *scanner = (OnigScanner *)malloc(sizeof(OnigScanner));
    if (!scanner) return 0;

    scanner->patterns = (OnigPattern **)malloc(sizeof(OnigPattern *) * count);
    if (!scanner->patterns) {
        free(scanner);
        return 0;
    }
    for (int i = 0; i < count; i++) {
        scanner->patterns[i] = (OnigPattern *)patterns[i];
    }
    scanner->count = count;
    return (uintptr_t)scanner;
}

/*
 * str_id identifies the bytes str[0..str_len): the caller passes a new value
 * whenever they change, and 0 to search every pattern without the cache.
 */
int find_next_match(
    uintptr_t scanner_ptr,
    const char *str, int str_len, int start_pos,
    int *result_buf, int result_buf_size,
    int options,
    uint64_t str_id
) {
    OnigScanner *scanner = (OnigScanner *)scanner_ptr;

    int best_idx = -1;
    int best_start = 0;

    for (int i = 0; i < scanner->count; i++) {
        OnigPattern *pat = scanner->patterns[i];
        int key = options & pat->anchor_bits;
        /* The result of a live \G depends on the start position, so it is never
           reused; with NOT_BEGIN_POSITION the anchor cannot match at all. */
        int cacheable = str_id != 0 &&
            (!pat->has_g_anchor || (options & ONIG_OPTION_NOT_BEGIN_POSITION));

        int reuse = cacheable &&
            pat->str_id == str_id &&
            pat->options == key &&
            pat->pos <= start_pos &&
            (!pat->matched || pat->region->beg[0] >= start_pos);

        if (!reuse) {
            g_search_count++;
            int r = onig_search(
                pat->regex,
                (const UChar *)str,
                (const UChar *)(str + str_len),
                (const UChar *)(str + start_pos),
                (const UChar *)(str + str_len),
                pat->region,
                (OnigOptionType)options
            );
            pat->matched = (char)(r >= 0);
            pat->str_id = cacheable ? str_id : 0;
            pat->pos = start_pos;
            pat->options = key;
        }

        if (pat->matched) {
            int match_start = pat->region->beg[0];
            if (best_idx < 0 || match_start < best_start) {
                best_idx = i;
                best_start = match_start;
            }
            /* Nothing starts before start_pos and a lower index wins a tie, so
               the remaining patterns cannot change the result. */
            if (match_start == start_pos) break;
        }
    }

    if (best_idx < 0) return -1;

    OnigRegion *best_region = scanner->patterns[best_idx]->region;
    int best_num_regs = best_region->num_regs;

    int slots_needed = 2 + best_num_regs * 2;
    if (slots_needed > result_buf_size) {
        if (result_buf_size >= 2) {
            best_num_regs = (result_buf_size - 2) / 2;
        } else {
            return -2;
        }
    }

    result_buf[0] = best_idx;
    result_buf[1] = best_num_regs;
    for (int i = 0; i < best_num_regs; i++) {
        result_buf[2 + i * 2]     = best_region->beg[i];
        result_buf[2 + i * 2 + 1] = best_region->end[i];
    }

    return best_num_regs;
}

void free_onig_scanner(uintptr_t scanner_ptr) {
    OnigScanner *scanner = (OnigScanner *)scanner_ptr;
    if (!scanner) return;
    free(scanner->patterns);
    free(scanner);
}

int get_last_onig_error(char *buf, int buf_size) {
    int len = g_last_error_len;
    if (len > buf_size - 1)
        len = buf_size - 1;
    memcpy(buf, g_last_error, len);
    buf[len] = '\0';
    return len;
}

unsigned int get_onig_search_count(void) {
    return g_search_count;
}
