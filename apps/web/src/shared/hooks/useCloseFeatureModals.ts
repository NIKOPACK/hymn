import { useEffect, useRef } from "react";

const CLOSE_FEATURE_MODALS_EVENT = "hymn:close-feature-modals";

export function dispatchCloseFeatureModals(): void {
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent(CLOSE_FEATURE_MODALS_EVENT));
  }
}

export function useCloseFeatureModals(onClose: () => void): void {
  const onCloseRef = useRef(onClose);

  useEffect(() => {
    onCloseRef.current = onClose;
  }, [onClose]);

  useEffect(() => {
    const handler = () => {
      onCloseRef.current();
    };
    window.addEventListener(CLOSE_FEATURE_MODALS_EVENT, handler);
    return () => {
      window.removeEventListener(CLOSE_FEATURE_MODALS_EVENT, handler);
    };
  }, []);
}
