/* Sony 3.4 rejects the full libnl family dump. Query only nl80211. */
extern int nl_cache_alloc_name(const char *, void **);
extern int genl_ctrl_resolve(void *, const char *);
extern void *genl_family_alloc(void);
extern void genl_family_set_id(void *, int);
extern void genl_family_set_name(void *, const char *);
extern void genl_family_put(void *);
extern int nl_cache_add(void *, void *);
extern void nl_cache_free(void *);
int genl_ctrl_alloc_cache(void *sock, void **out) {
    int id = genl_ctrl_resolve(sock, "nl80211");
    if (id < 0)
        return id;
    int ret = nl_cache_alloc_name("genl/family", out);
    if (ret < 0)
        return ret;
    void *f = genl_family_alloc();
    if (!f) {
        nl_cache_free(*out);
        return -5;
    }
    genl_family_set_id(f, id);
    genl_family_set_name(f, "nl80211");
    ret = nl_cache_add(*out, f);
    genl_family_put(f);
    if (ret < 0)
        nl_cache_free(*out);
    return ret;
}
