import type { TestResult, TestStep } from "@playwright/test/reporter";
export type TestStatus = "success" | "failure" | "timeout" | "skip";
export type StepStatus = "success" | "failure" | "timeout";
export declare function deriveTestStatus(result: TestResult): TestStatus;
export declare function deriveStepStatus(step: TestStep): StepStatus;
//# sourceMappingURL=status.d.ts.map