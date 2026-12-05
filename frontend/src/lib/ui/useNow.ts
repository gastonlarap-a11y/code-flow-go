import { useEffect, useState } from "react";

/**
 * The current time, re-read every `everyMs`. For text that says how long ago something happened
 * and would otherwise go on saying "just now" for as long as nothing else re-rendered it.
 */
export function useNow(everyMs = 60_000): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), everyMs);
    return () => clearInterval(id);
  }, [everyMs]);
  return now;
}
