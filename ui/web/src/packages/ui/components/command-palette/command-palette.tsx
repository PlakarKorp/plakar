import clsx from "clsx";
import {
  Autocomplete,
  Collection,
  Header,
  Input,
  LinkProps,
  Menu,
  MenuItem,
  MenuSection,
  SearchField,
  useFilter,
} from "react-aria-components";

import { Icon, IconType } from "..";
import { Kbd } from "../kbd/kbd";
import { Modal } from "../modal/modal";
import { Typography } from "../typography/typography";

export type CommandPaletteItem = {
  id: string;
  label: string;
  icon?: IconType;
  /** Where the item sits, e.g. its section in the navigation. */
  hint?: string;
  /** Extra words the search matches, e.g. synonyms. */
  keywords?: string[];
  href?: LinkProps["href"];
  onAction?: () => void;
};

export type CommandPaletteSection = {
  id: string;
  label: string;
  items: CommandPaletteItem[];
};

type CommandPaletteProps = {
  isOpen: boolean;
  onOpenChange: (isOpen: boolean) => void;
  sections: CommandPaletteSection[];
  placeholder?: string;
};

/** Search box over pages and actions, opened from the keyboard. */
export function CommandPalette({
  isOpen,
  onOpenChange,
  sections,
  placeholder = "Go to a page or run an action…",
}: CommandPaletteProps) {
  const { contains } = useFilter({ sensitivity: "base" });
  const nonEmpty = sections.filter((section) => section.items.length > 0);

  const close = () => onOpenChange(false);

  return (
    <Modal
      isOpen={isOpen}
      onOpenChange={onOpenChange}
      isDismissable
      aria-label="Command palette"
      className="items-start pt-[12vh]"
    >
      <Modal.Dialog className="w-[min(40rem,calc(100vw-2rem))] overflow-hidden">
        <Autocomplete filter={contains}>
          <SearchField
            aria-label="Search"
            autoFocus
            className="border-secondary flex items-center gap-2 border-b px-4"
          >
            <Icon type="magnifying-glass" size="md" className="text-tertiary" />
            <Input
              placeholder={placeholder}
              className="text-primary placeholder:text-tertiary h-12 flex-1 bg-transparent text-sm outline-none [&::-webkit-search-cancel-button]:hidden"
            />
          </SearchField>
          <Menu
            items={nonEmpty}
            aria-label="Results"
            className="max-h-[50vh] overflow-y-auto p-1 outline-none"
            onAction={close}
            renderEmptyState={() => (
              <Typography
                as="p"
                size="sm"
                className="text-tertiary px-3 py-6 text-center"
              >
                Nothing matches.
              </Typography>
            )}
          >
            {(section) => (
              <MenuSection id={section.id} className="not-first:mt-2">
                <Header className="text-tertiary px-3 py-1 text-xs font-medium">
                  {section.label}
                </Header>
                <Collection items={section.items}>
                  {(item) => (
                    <MenuItem
                      id={item.id}
                      textValue={[item.label, item.hint, ...(item.keywords ?? [])]
                        .filter(Boolean)
                        .join(" ")}
                      href={item.href}
                      onAction={item.onAction}
                      className={clsx(
                        "flex cursor-pointer items-center gap-3 rounded-md px-3 py-2 outline-none",
                        "text-primary data-focused:bg-accent-quaternary data-hovered:bg-primary-hover"
                      )}
                    >
                      {item.icon && (
                        <Icon
                          type={item.icon}
                          size="md"
                          className="text-tertiary shrink-0"
                        />
                      )}
                      <Typography as="span" size="sm" className="flex-1 truncate">
                        {item.label}
                      </Typography>
                      {item.hint && (
                        <Typography
                          as="span"
                          size="xs"
                          className="text-tertiary shrink-0"
                        >
                          {item.hint}
                        </Typography>
                      )}
                    </MenuItem>
                  )}
                </Collection>
              </MenuSection>
            )}
          </Menu>
        </Autocomplete>
        <div className="border-secondary text-tertiary flex items-center justify-end gap-4 border-t px-4 py-2 text-xs">
          <span className="flex items-center gap-1">
            <Kbd keys={["Enter"]} /> to open
          </span>
          <span className="flex items-center gap-1">
            <Kbd keys={["ArrowUp"]} />
            <Kbd keys={["ArrowDown"]} /> to browse
          </span>
          <span className="flex items-center gap-1">
            <Kbd keys={["Escape"]} /> to close
          </span>
        </div>
      </Modal.Dialog>
    </Modal>
  );
}
