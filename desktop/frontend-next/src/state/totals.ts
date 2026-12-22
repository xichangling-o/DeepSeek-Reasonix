import type { SessionStatus } from "../port/port";
import { quoteAmount } from "./usage";

// Pane 每次读取 /status 后把它折叠成转录的用量事件；纯函数收在这里，
// 让 Pane 少一屏算术。
export const totalsOf = (st: SessionStatus) => ({
  kind: "__totals",
  hit: st.cacheHit,
  miss: st.cacheMiss,
  cost: quoteAmount(st.sessionCostQuote),
  currency: st.sessionCostQuote?.selected?.currency || st.sessionCostQuote?.original.currency,
  coverage: st.sessionCostQuote?.coverage,
  incompleteReason: st.sessionCostQuote?.incompleteReason,
});
