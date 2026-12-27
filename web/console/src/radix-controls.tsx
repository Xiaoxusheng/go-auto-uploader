import * as DropdownMenu from '@radix-ui/react-dropdown-menu'
import * as Select from '@radix-ui/react-select'
import * as Switch from '@radix-ui/react-switch'
import {
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Copy,
  Eye,
  KeyRound,
  Loader2,
  MoreHorizontal,
  Pause,
  Play,
  RefreshCw,
  Trash2,
  Zap,
} from 'lucide-react'

export type SelectOption = {
  value: string | number
  label: string
  disabled?: boolean
}

export type RadixSelectProps = {
  value: string | number | null | undefined
  options: SelectOption[]
  placeholder?: string
  disabled?: boolean
  ariaLabel?: string
  onChange: (value: string | number) => void
}

/**
 * 统一封装的 Radix UI Select，替换全站手写下拉菜单。
 * 内部以索引 token 编码选项值，天然兼容空字符串 ""、数字 0 等业务枚举值。
 */
export function RadixSelect({
  value,
  options,
  placeholder = '请选择',
  disabled = false,
  ariaLabel,
  onChange,
}: RadixSelectProps) {
  const safeOptions = Array.isArray(options) ? options : []
  const selectedIndex = safeOptions.findIndex((o) => o.value === value)
  const selectedOption = selectedIndex >= 0 ? safeOptions[selectedIndex] : undefined
  const selectedToken = selectedIndex >= 0 ? `opt_${selectedIndex}` : undefined

  return (
    <Select.Root
      value={selectedToken}
      disabled={disabled}
      onValueChange={(token) => {
        const idx = Number(token.slice(4))
        const hit = safeOptions[idx]
        if (hit && hit.value !== value) {
          onChange(hit.value)
        }
      }}
    >
      <Select.Trigger
        className="xsel-btn rx-select-trigger"
        aria-label={ariaLabel || placeholder}
      >
        <span className={selectedOption ? 'rx-select-value' : 'ph rx-select-value'}>
          <Select.Value placeholder={placeholder}>
            {selectedOption ? selectedOption.label : undefined}
          </Select.Value>
        </span>
        <Select.Icon className="rx-select-icon">
          <ChevronDown className="arrow" size={14} strokeWidth={2} />
        </Select.Icon>
      </Select.Trigger>
      <Select.Portal>
        <Select.Content
          className="rx-select-content"
          position="popper"
          sideOffset={6}
          collisionPadding={10}
        >
          <Select.ScrollUpButton className="rx-select-scroll">
            <ChevronUp size={13} strokeWidth={2} />
          </Select.ScrollUpButton>
          <Select.Viewport className="rx-select-viewport">
            {safeOptions.map((opt, idx) => (
              <Select.Item
                key={`${idx}-${String(opt.value)}`}
                value={`opt_${idx}`}
                disabled={Boolean(opt.disabled)}
                className="rx-select-item"
              >
                <Select.ItemText>{opt.label}</Select.ItemText>
                <Select.ItemIndicator className="rx-select-check">
                  <Check size={13} strokeWidth={2.3} />
                </Select.ItemIndicator>
              </Select.Item>
            ))}
          </Select.Viewport>
          <Select.ScrollDownButton className="rx-select-scroll">
            <ChevronDown size={13} strokeWidth={2} />
          </Select.ScrollDownButton>
        </Select.Content>
      </Select.Portal>
    </Select.Root>
  )
}

export type RadixSwitchProps = {
  checked: boolean
  disabled?: boolean
  loading?: boolean
  small?: boolean
  ariaLabel?: string
  title?: string
  onChange: (next: boolean) => void
}

/**
 * 统一封装的 Radix UI Switch，替换全站手写开关。
 * 保留 .xsw / .sm / .is-on 语义类，兼容现有设置行和直播卡片布局规则。
 */
export function RadixSwitch({
  checked,
  disabled = false,
  loading = false,
  small = false,
  ariaLabel,
  title,
  onChange,
}: RadixSwitchProps) {
  const isDisabled = Boolean(disabled || loading)
  const cls = [
    'xsw',
    'rx-switch',
    small ? 'sm' : '',
    checked ? 'is-on' : '',
    loading ? 'is-loading' : '',
    isDisabled ? 'is-disabled' : '',
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <Switch.Root
      checked={Boolean(checked)}
      disabled={isDisabled}
      aria-label={ariaLabel}
      title={title}
      className={cls}
      onCheckedChange={(next) => {
        if (!isDisabled) onChange(next)
      }}
    >
      <Switch.Thumb className="knob rx-switch-thumb">
        {loading ? <Loader2 size={10} className="spin" strokeWidth={2.6} /> : null}
      </Switch.Thumb>
    </Switch.Root>
  )
}

export type MenuItemDef = {
  key: string
  label: string
  icon?: string
  danger?: boolean
  disabled?: boolean
  separatorBefore?: boolean
}

export type RadixMenuProps = {
  ariaLabel?: string
  title?: string
  variant?: 'toolbar' | 'card'
  items: MenuItemDef[]
  onSelect: (key: string) => void
}

function renderMenuIcon(name?: string) {
  const props = { size: 14, strokeWidth: 1.9, className: 'rx-menu-ic' }
  switch (name) {
    case 'eye':
      return <Eye {...props} />
    case 'refresh':
      return <RefreshCw {...props} />
    case 'zap':
      return <Zap {...props} />
    case 'play':
      return <Play {...props} />
    case 'pause':
      return <Pause {...props} />
    case 'copy':
      return <Copy {...props} />
    case 'trash':
      return <Trash2 {...props} />
    case 'key':
      return <KeyRound {...props} />
    case 'check':
      return <CheckCircle2 {...props} />
    default:
      return null
  }
}

/**
 * 统一封装的 Radix UI DropdownMenu，替换总览页与直播卡片的「...」操作菜单。
 */
export function RadixDropdownMenu({
  ariaLabel = '更多操作',
  title = '更多操作',
  variant = 'toolbar',
  items,
  onSelect,
}: RadixMenuProps) {
  const safeItems = Array.isArray(items) ? items : []
  return (
    <DropdownMenu.Root modal={false}>
      <DropdownMenu.Trigger asChild>
        <button
          type="button"
          className={variant === 'card' ? 'more rx-menu-trigger' : 'icobtn rx-menu-trigger is-toolbar'}
          title={title}
          aria-label={ariaLabel}
          onClick={(e) => e.stopPropagation()}
        >
          <MoreHorizontal size={variant === 'card' ? 15 : 16} strokeWidth={2} />
        </button>
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          className="rx-menu-content"
          align="end"
          sideOffset={6}
          collisionPadding={10}
          onClick={(e) => e.stopPropagation()}
        >
          {safeItems.map((item) => (
            <div key={item.key}>
              {item.separatorBefore ? <DropdownMenu.Separator className="rx-menu-sep" /> : null}
              <DropdownMenu.Item
                className={`rx-menu-item${item.danger ? ' is-danger' : ''}`}
                disabled={Boolean(item.disabled)}
                onSelect={() => onSelect(item.key)}
              >
                {renderMenuIcon(item.icon)}
                <span>{item.label}</span>
              </DropdownMenu.Item>
            </div>
          ))}
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  )
}
