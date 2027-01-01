import clsx from "clsx";
import { PropsWithChildren } from "react";
import { Text } from "react-aria-components";

import { Typography } from "../typography/typography";

type FieldSupportTextProps = PropsWithChildren & {
  className?: string;

  /**
   * Set inside a react-aria field, so that the field is described by this
   * text. Elsewhere the slot would be unknown or would describe a dialog.
   */
  slot?: "description";
};

export function FieldSupportText({
  children,
  className,
  slot,
}: FieldSupportTextProps) {
  return (
    <Typography
      {...(slot && { as: Text, slot, elementType: "p" })}
      variant="body"
      size="xs"
      className={clsx(
        "text-quaternary",
        "group-data-invalid:text-error",
        className
      )}
    >
      {children}
    </Typography>
  );
}
