load("//tools:build_rules/shims.bzl", "go_library", "go_test")

package(default_visibility = ["//kythe:default_visibility"])

go_library(
    name = "web",
    srcs = ["web.go"],
    importpath = "kythe.io/kythe/go/services/web",
    deps = [
        "//kythe/go/util/httpencoding",
        "@org_golang_google_protobuf//encoding/protojson",
        "@org_golang_google_protobuf//proto",
    ],
)

go_test(
    name = "web_test",
    size = "small",
    srcs = ["web_test.go"],
    library = ":web",
    visibility = ["//visibility:private"],
    deps = [
        "//kythe/proto:filetree_go_proto",
        "@com_github_google_go_cmp//cmp",
        "@org_golang_google_protobuf//testing/protocmp",
    ],
)
