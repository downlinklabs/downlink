import type { Reporter, TestCase, TestResult, TestStep } from "@playwright/test/reporter";
export interface SyntheticsReporterOptions {
    pushgatewayUrl?: string;
    jobName?: string;
}
export default class SyntheticsReporter implements Reporter {
    private registry;
    private stepHistogram;
    private gateway;
    private jobName;
    constructor(options?: SyntheticsReporterOptions);
    onStepEnd(test: TestCase, _result: TestResult, step: TestStep): void;
    onTestEnd(_test: TestCase, _result: TestResult): Promise<void>;
}
//# sourceMappingURL=index.d.ts.map