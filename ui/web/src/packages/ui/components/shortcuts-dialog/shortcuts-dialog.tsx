import { ReactNode } from "react";

import { KbdSequence } from "../kbd/kbd";
import { Modal } from "../modal/modal";
import { Typography } from "../typography/typography";

export type Shortcut = {
  label: string;
  /** Chords pressed one after the other, e.g. `[["G"], ["D"]]`. */
  sequence: string[][];
};

export type ShortcutGroup = {
  label: string;
  /** One line under the group title, e.g. where the shortcuts apply. */
  description?: string;
  shortcuts: Shortcut[];
};

type ShortcutsDialogProps = {
  isOpen: boolean;
  onOpenChange: (isOpen: boolean) => void;
  groups: ShortcutGroup[];
  footer?: ReactNode;
};

/** Every keyboard shortcut of the app, by group. */
export function ShortcutsDialog({
  isOpen,
  onOpenChange,
  groups,
  footer,
}: ShortcutsDialogProps) {
  return (
    <Modal
      isOpen={isOpen}
      onOpenChange={onOpenChange}
      isDismissable
      aria-label="Keyboard shortcuts"
    >
      <Modal.Dialog className="w-[min(44rem,calc(100vw-2rem))]">
        <Modal.Header
          title="Keyboard shortcuts"
          description="Shortcuts follow the character a key produces: they work on AZERTY as well as QWERTY keyboards."
        />
        <Modal.Content className="grid gap-x-8 gap-y-6 sm:grid-cols-2">
          {groups.map((group) => (
            <section key={group.label} className="flex flex-col gap-1">
              <Typography as="h3" size="sm" weight="medium">
                {group.label}
              </Typography>
              {group.description && (
                <Typography as="p" size="xs" className="text-tertiary">
                  {group.description}
                </Typography>
              )}
              <dl className="mt-1 flex flex-col">
                {group.shortcuts.map((shortcut) => (
                  <div
                    key={shortcut.label}
                    className="flex items-center justify-between gap-4 py-1"
                  >
                    <dt>
                      <Typography as="span" size="sm" className="text-secondary">
                        {shortcut.label}
                      </Typography>
                    </dt>
                    <dd>
                      <KbdSequence sequence={shortcut.sequence} />
                    </dd>
                  </div>
                ))}
              </dl>
            </section>
          ))}
        </Modal.Content>
        {footer && (
          <Modal.Footer className="text-tertiary text-left text-xs">
            {footer}
          </Modal.Footer>
        )}
      </Modal.Dialog>
    </Modal>
  );
}
