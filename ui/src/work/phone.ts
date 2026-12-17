import { useEffect, useState } from "react";

// usePhone says whether the screen is a phone's, where the app shows a tab bar and no sidebar.
export function usePhone(): boolean {
  const query = "(max-width: 820px)";
  const [phone, setPhone] = useState(() => matchMedia(query).matches);
  useEffect(() => {
    const mq = matchMedia(query);
    const on = () => setPhone(mq.matches);
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, []);
  return phone;
}
