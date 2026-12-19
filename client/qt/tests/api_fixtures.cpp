// JSON fixtures for test_api_types.cpp, in their own file: moc cannot tokenize multi-line raw strings.
namespace fx {
extern const char *const k0;
const char *const k0 = R"({"revision":42,"mode":"rule",
            "tun":{"enabled":false,"available":false,"reason":"foreign_tun"},
            "systemProxy":{"enabled":true,"desktop":"kde","bypass":["localhost","::1"]},
            "ports":{"mixed":7897,"socks":0,"http":0,"sharedInbound":7890,"entry":7880},
            "activeProfile":"p_良心云","dataplane":{"running":true,"version":"v1.19.29","lastApplyError":""},
            "foreignTun":["Meta"]})";
extern const char *const k1;
const char *const k1 = R"({"active":"p_1","items":[{"id":"p_1","name":"良心云",
            "type":"remote","urlMasked":"https://example.com/…","updatedAt":"2026-12-18T23:32:00Z","autoUpdateMinutes":1440,
            "usage":{"upload":12805313808,"download":11086932053,"total":549755813888,"expire":"2027-01-03T00:00:00Z"},
            "lastError":""},{"id":"p_2","name":"本地","type":"local","updatedAt":"","lastError":"boom"}]})";
extern const char *const k2;
const char *const k2 = R"([{"name":"良心云","type":"select","now":"🇺🇸美国洛杉矶01",
            "hidden":false,"icon":"","all":[{"name":"🇺🇸美国洛杉矶01","type":"vless","udp":true,"delay":182,"alive":true},
            {"name":"🇭🇰香港01","type":"trojan","udp":false,"delay":0,"alive":false}]},{"name":"GLOBAL","type":"select",
            "now":"良心云","hidden":true,"all":[]}])";
extern const char *const k3;
const char *const k3 = R"({"节点名":182,"另一个":0})";
extern const char *const k4;
const char *const k4 = R"({"uploadTotal":10,"downloadTotal":20,"items":[{"id":"a","host":"google.com",
            "destination":"1.2.3.4:443","source":"192.168.250.93:51000","network":"tcp","process":"firefox","rule":"DOMAIN-SUFFIX","rulePayload":"google.com",
            "chains":["节点","组"],"upload":1,"download":2,"upSpeed":3,"downSpeed":4,"start":"2026-12-18T10:00:00Z"}]})";
extern const char *const k5;
const char *const k5 = R"([{"type":"DOMAIN-SUFFIX","payload":"bilibili.com",
            "proxy":"DIRECT","source":"enhancement:rules"}])";
extern const char *const k6;
const char *const k6 = R"({"profiles":2,"enhancements":11,"active":"p_1",
            "skipped":["x"]})";
extern const char *const k7;
const char *const k7 = R"({"error":{"code":"revision_conflict","message":"changed"}})";
extern const char *const k8;
const char *const k8 = R"({"code":"tun_unavailable"})";
extern const char *const k9;
const char *const k9 = R"({"error":{"code":"revision_conflict","message":"x"}})";
}  // namespace fx
