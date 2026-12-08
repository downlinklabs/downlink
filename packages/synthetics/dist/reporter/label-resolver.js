import path from "node:path";
export function resolveTestSuite(test) {
    let suite = test.parent;
    while (suite) {
        if (suite.type === "describe")
            return suite.title;
        if (suite.type === "file")
            return path.basename(suite.title);
        suite = suite.parent;
    }
    return "unknown";
}
//# sourceMappingURL=label-resolver.js.map