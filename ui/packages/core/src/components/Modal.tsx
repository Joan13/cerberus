import React, { useEffect } from "react";
import { Icon } from "./Icon";

export interface ModalProps {
  title: string;
  eyebrow?: string;
  onClose: () => void;
  children: React.ReactNode;
  footer?: React.ReactNode;
  wide?: boolean;
}

/** Shared dialog chrome: scrim, escape-to-close, and a consistent head/foot. */
export const Modal: React.FC<ModalProps> = ({
  title,
  eyebrow,
  onClose,
  children,
  footer,
  wide,
}) => {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  return (
    <div
      className="oc-scrim"
      role="dialog"
      aria-modal="true"
      aria-label={title}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className={`oc-modal${wide ? " oc-modal--wide" : ""}`}>
        <div className="oc-modal__head">
          <div style={{ minWidth: 0 }}>
            {eyebrow && <div className="oc-rail">{eyebrow}</div>}
            <h2 className="oc-modal__title">{title}</h2>
          </div>
          <button
            type="button"
            className="oc-icon-btn"
            onClick={onClose}
            aria-label="Close"
          >
            <Icon name="close" size={18} />
          </button>
        </div>
        <div className="oc-modal__body">{children}</div>
        {footer && <div className="oc-modal__foot">{footer}</div>}
      </div>
    </div>
  );
};
