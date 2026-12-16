load("//tools:build_rules/shims.bzl", "go_library", "go_test")

package(default_visibility = ["//kythe:default_visibility"])

go_library(
    name = "graph",
    srcs = ["graph.go"],
    importpath = "kythe.io/kythe/go/services/graph",
    deps = [
        "//kythe/go/services/web",
        "//kythe/go/services/xrefs",
        "//kythe/go/util/log",
        "//kythe/proto:common_go_proto",
        "//kythe/proto:graph_go_proto",
    ],
)

go_test(
    name = "graph_test",
    size = "small",
    srcs = ["graph_test.go"],
    library = ":graph",
    visibility = ["//visibility:private"],
    deps = [
        "//kythe/go/services/xrefs",
        "//kythe/proto:graph_go_proto",
        "@org_golang_google_grpc//codes",
        "@org_golang_google_grpc//status",
    ],
)
