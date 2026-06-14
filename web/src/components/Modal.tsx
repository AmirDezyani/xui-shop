// Native <dialog> wrapper: free focus trap, ESC, and backdrop. Styled
// with the DS xs-dialog classes (the ::backdrop adaptation lives in
// styles/components.css).
import { useEffect, useRef, type ReactNode } from "react";
import { useT } from "../i18n";
import { IconButton } from "./ds/IconButton";

interface ModalProps {
  open: boolean;
  title: string;
  onClose: () => void;
  children: ReactNode;
}

export function Modal({ open, title, onClose, children }: ModalProps) {
  const ref = useRef<HTMLDialogElement>(null);
  const t = useT();

  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (open && !d.open) d.showModal();
    if (!open && d.open) d.close();
  }, [open]);

  return (
    <dialog ref={ref} onClose={onClose} onCancel={onClose} className="xs-dialog w-full">
      {open && (
        <>
          <header className="xs-dialog__header flex items-center justify-between gap-3">
            <h2 className="xs-dialog__title">{title}</h2>
            <IconButton icon="x" label={t("common.close")} onClick={onClose} />
          </header>
          <div className="xs-dialog__body">{children}</div>
        </>
      )}
    </dialog>
  );
}
