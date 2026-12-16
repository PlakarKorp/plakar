import {
  Checkbox,
  CountBadge,
  FieldButton,
  Icon,
  IconType,
  Kbd,
  Link,
  TagToggleGroup,
  Typography,
} from "@plakar-ui/ui/components";
import { ReactTable as TanstackTable, RowData } from "@tanstack/react-table";
import clsx from "clsx";
import { ReactNode, useRef } from "react";
import {
  Autocomplete,
  Button,
  Dialog,
  DialogTrigger,
  Input,
  ListBox,
  ListBoxItem,
  Popover,
  SearchField,
  Select,
  useFilter,
} from "react-aria-components";

import { useDebouncedSearch } from "../../hooks/use-debounced-search";
import {
  SEARCH_SHORTCUT,
  useSearchShortcut,
} from "../filter-panel/use-search-shortcut";
import { AppTableFeatures } from "../paginated-table/table-features";

const ALL = "__all__";

/** Options past this count get a search box above them. */
const SEARCHABLE_FROM = 8;

const POPOVER =
  "border-primary bg-overlay flex max-h-80 min-w-56 flex-col overflow-hidden rounded-lg border shadow-lg outline-none";

const TRIGGER = clsx(
  "inline-flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 text-sm outline-0",
  "data-focus-visible:outline-focus data-focus-visible:outline-2"
);

const IDLE =
  "border-secondary bg-primary text-secondary data-hovered:bg-primary-hover data-hovered:text-primary";

const ACTIVE =
  "border-accent bg-accent-quaternary text-accent data-hovered:bg-accent-tertiary";

function FilterBarRoot({ children }: { children: ReactNode }) {
  return (
    <div
      data-filter-panel
      className="border-secondary bg-primary divide-secondary w-full divide-y rounded-lg border shadow-xs"
    >
      {children}
    </div>
  );
}

function FilterBarRow({ children }: { children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-2 px-2 py-2">
      {children}
    </div>
  );
}

/** Pushes what follows it to the end of the row. */
function FilterBarSpacer() {
  return <span className="flex-1" />;
}

type FilterBarSearchProps = {
  value: string;
  placeholder: string;
  "aria-label": string;
  onSearch: (value: string) => void;
};

function FilterBarSearch({
  value,
  placeholder,
  "aria-label": ariaLabel,
  onSearch,
}: FilterBarSearchProps) {
  const search = useDebouncedSearch(value, onSearch);
  const inputRef = useRef<HTMLInputElement>(null);
  useSearchShortcut(inputRef);

  return (
    <SearchField
      aria-label={ariaLabel}
      value={search.value}
      onChange={search.change}
      onClear={search.clear}
      className={clsx(
        "border-secondary bg-primary flex h-8 w-80 min-w-0 items-center gap-2 rounded-lg border px-2.5 max-md:w-full",
        "has-data-focused:border-accent"
      )}
    >
      <Icon type="magnifying-glass" size="sm" className="text-tertiary" />
      <Input
        ref={inputRef}
        placeholder={placeholder}
        className="placeholder:text-tertiary text-primary min-w-0 flex-1 bg-transparent font-sans text-sm outline-none [&::-webkit-search-cancel-button]:hidden"
      />
      {search.value ? (
        <FieldButton slot="close" icon="close" aria-label="Clear search" />
      ) : (
        <Kbd keys={[SEARCH_SHORTCUT]} className="max-sm:hidden" />
      )}
    </SearchField>
  );
}

export type FilterBarOption = {
  id: string;
  name: string;
  icon?: IconType;
  count?: number;
};

type FilterBarFacetProps = {
  label: string;
  value: string | undefined;
  options: FilterBarOption[];
  /** First option, which clears the facet. Left out, the facet cannot be cleared. */
  allLabel?: string;
  onChange: (value: string | undefined) => void;
};

/** A dropdown button over the values of one facet, each with its count. */
function FilterBarFacet({
  label,
  value,
  options,
  allLabel,
  onChange,
}: FilterBarFacetProps) {
  const { contains } = useFilter({ sensitivity: "base" });
  const selected = options.find((option) => option.id === value);
  const isActive = !!value && !!allLabel;
  const items: FilterBarOption[] = allLabel
    ? [{ id: ALL, name: allLabel }, ...options]
    : options;

  const list = (
    <ListBox
      items={items}
      aria-label={label}
      className="max-h-72 overflow-y-auto p-1 outline-none"
      renderEmptyState={() => (
        <Typography as="p" size="sm" className="text-tertiary px-2 py-3">
          Nothing matches.
        </Typography>
      )}
    >
      {(option) => (
        <ListBoxItem
          id={option.id}
          textValue={option.name}
          className="text-primary data-focused:bg-tertiary data-selected:bg-accent-quaternary flex cursor-pointer items-center gap-2 rounded-sm px-2 py-1.5 outline-none"
        >
          {option.icon && (
            <Icon type={option.icon} size="md" className="text-secondary" />
          )}
          <Typography as="span" size="sm" className="flex-1 truncate">
            {option.name}
          </Typography>
          {option.count !== undefined && (
            <CountBadge>{option.count}</CountBadge>
          )}
        </ListBoxItem>
      )}
    </ListBox>
  );

  return (
    <Select
      aria-label={label}
      value={value ?? (allLabel ? ALL : null)}
      onChange={(key) => onChange(key && key !== ALL ? String(key) : undefined)}
    >
      <Button className={clsx(TRIGGER, isActive ? ACTIVE : IDLE)}>
        <span className="max-w-56 truncate">
          <span className="font-medium">{label}</span>
          {selected && (isActive || !allLabel) && `: ${selected.name}`}
        </span>
        <Icon type="chevron-down" size="sm" />
      </Button>
      <Popover placement="bottom start" offset={4} className={POPOVER}>
        {options.length >= SEARCHABLE_FROM ? (
          <Autocomplete filter={contains}>
            <SearchField
              aria-label={`Search ${label.toLowerCase()}`}
              autoFocus
              className="border-secondary flex items-center gap-2 border-b px-2.5"
            >
              <Icon
                type="magnifying-glass"
                size="sm"
                className="text-tertiary"
              />
              <Input
                placeholder="Search…"
                className="text-primary placeholder:text-tertiary h-9 flex-1 bg-transparent text-sm outline-none"
              />
            </SearchField>
            {list}
          </Autocomplete>
        ) : (
          list
        )}
      </Popover>
    </Select>
  );
}

export type FilterBarChip = {
  id: string;
  label: string;
  count?: number;
  icon?: IconType;
};

type FilterBarChipsProps = {
  "aria-label": string;
  items: FilterBarChip[];
  selectedId: string | undefined;
  onSelect: (id: string | undefined) => void;
};

/** Quick toggles with counts. Pressing the selected one clears it. */
function FilterBarChips({
  "aria-label": ariaLabel,
  items,
  selectedId,
  onSelect,
}: FilterBarChipsProps) {
  return (
    <TagToggleGroup
      aria-label={ariaLabel}
      selectionMode="single"
      selectedKeys={selectedId ? [selectedId] : []}
      onSelectionChange={(keys) => {
        const [key] = [...keys];
        onSelect(key === undefined ? undefined : String(key));
      }}
    >
      {items.map((chip) => (
        <TagToggleGroup.Button
          key={chip.id}
          id={chip.id}
          leftIcon={chip.icon}
          className="py-0.5"
        >
          {chip.label}
          {chip.count !== undefined && (
            <span className="ml-1.5 tabular-nums opacity-70">{chip.count}</span>
          )}
        </TagToggleGroup.Button>
      ))}
    </TagToggleGroup>
  );
}

function FilterBarClear({ onClear }: { onClear: (() => void) | undefined }) {
  if (!onClear) {
    return null;
  }

  return (
    <Link onPress={onClear} className="flex px-1">
      <Typography as="span" size="xs" weight="medium">
        Clear filters
      </Typography>
    </Link>
  );
}

type FilterBarColumnsProps<T extends RowData> = {
  table: TanstackTable<AppTableFeatures, T>;
};

/**
 * Shows or hides the columns of a table. A column is listed when its meta
 * gives it a label and it can hide.
 */
function FilterBarColumns<T extends RowData>({
  table,
}: FilterBarColumnsProps<T>) {
  const columns = table
    .getAllLeafColumns()
    .filter((column) => column.getCanHide() && column.columnDef.meta?.label);

  return (
    <DialogTrigger>
      <Button aria-label="Columns" className={clsx(TRIGGER, IDLE, "px-2")}>
        <Icon type="table-columns" size="sm" />
      </Button>
      <Popover placement="bottom end" offset={4} className={POPOVER}>
        <Dialog
          aria-label="Visible columns"
          className="flex flex-col p-1 outline-none"
        >
          <Typography
            as="span"
            size="xs"
            weight="medium"
            className="text-tertiary px-2 py-1"
          >
            Visible columns
          </Typography>
          {columns.map((column) => (
            <Checkbox
              key={column.id}
              isSelected={column.getIsVisible()}
              onChange={(isVisible) => column.toggleVisibility(isVisible)}
              label={column.columnDef.meta?.label}
              className="data-hovered:bg-tertiary rounded-sm px-2 py-1.5"
            />
          ))}
          <Link
            onPress={() => table.resetColumnVisibility(true)}
            className="border-secondary mt-1 flex border-t px-2 pt-2 pb-1"
          >
            <Typography as="span" size="xs" weight="medium">
              Reset columns
            </Typography>
          </Link>
        </Dialog>
      </Popover>
    </DialogTrigger>
  );
}

/**
 * A one-line filter bar above a table: search, one dropdown per facet, quick
 * chips and a column picker.
 */
export const FilterBar = Object.assign(FilterBarRoot, {
  Row: FilterBarRow,
  Spacer: FilterBarSpacer,
  Search: FilterBarSearch,
  Facet: FilterBarFacet,
  Chips: FilterBarChips,
  Clear: FilterBarClear,
  Columns: FilterBarColumns,
});
