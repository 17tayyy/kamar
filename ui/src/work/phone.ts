import { useEffect, useState } from "react";

// usePhone says whether the screen is a phone's, where the app shows a tab bar and no sidebar.
export const usePhone = () => useWidth("(max-width: 820px)");

// useMedium says whether the window has no room for the folders of the brain, a note and the graph, all at once.
export const useMedium = () => useWidth("(max-width: 1279px)");

function useWidth(query: string): boolean {
  const [phone, setPhone] = useState(() => matchMedia(query).matches);
  useEffect(() => {
    const mq = matchMedia(query);
    const on = () => setPhone(mq.matches);
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, []);
  return phone;
}
