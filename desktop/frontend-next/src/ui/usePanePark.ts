import { useEffect, useRef } from "react";

// 切走时把 pane 停放掉（见 state/park.ts 的折叠），回到前台时重开：
// 重建由调用方给（/history 重读），这里只负责「离开即停、回来即开」的时机。
// 等人决策的 pane 不停放——那个问题正是回来的理由。
export function usePanePark(o: {
  visible: boolean;
  blocked: boolean;
  parked?: boolean;
  park: () => void;
  reopen: () => void;
}): { current: boolean } {
  const parkedRef = useRef(false);
  parkedRef.current = o.parked === true;
  const wasVisible = useRef(o.visible);
  useEffect(() => {
    if (wasVisible.current === o.visible) return;
    const leaving = wasVisible.current;
    wasVisible.current = o.visible;
    if (leaving && !o.blocked) o.park();
    if (!leaving && parkedRef.current) o.reopen();
  }, [o.visible, o.blocked, o.park, o.reopen]);
  return parkedRef;
}
