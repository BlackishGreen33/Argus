import type { ComponentRecord, CveRecord } from "@/types/domain";

import demo from "../../../backend/demo.json";

export const demoComponents: ComponentRecord[] = demo.components;
export const demoCves = demo.cves as CveRecord[];
