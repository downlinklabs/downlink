export function deriveTestStatus(result) {
    switch (result.status) {
        case "passed":
            return "success";
        case "timedOut":
            return "timeout";
        case "skipped":
            return "skip";
        case "failed":
        case "interrupted":
        default:
            return "failure";
    }
}
export function deriveStepStatus(step) {
    if (!step.error)
        return "success";
    if (/timeout/i.test(step.error.message ?? ""))
        return "timeout";
    return "failure";
}
//# sourceMappingURL=status.js.map