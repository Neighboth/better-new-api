import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SettingsSwitchField } from '../components/settings-form-layout'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

interface GroupRateLimitSectionProps {
  enabled: boolean
}

export function GroupRateLimitSection({ enabled }: GroupRateLimitSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const [draftEnabled, setDraftEnabled] = useState<boolean | null>(null)
  const isEnabled = draftEnabled ?? enabled

  const handleToggle = async (checked: boolean) => {
    try {
      await updateOption.mutateAsync({
        key: 'console_setting.group_rate_limit_box_enabled',
        value: checked,
      })
      setDraftEnabled(checked)
      toast.success(t('Setting saved'))
    } catch {
      toast.error(t('Failed to save setting'))
    }
  }

  return (
    <SettingsSection
      title={t('Group Request Rate Limit Box')}
      description={t(
        'Control whether the Group Request Rate Limit card is shown on the Overview dashboard.'
      )}
    >
      <SettingsSwitchField
        label={t('Enable Group Request Rate Limit Box')}
        description={t(
          'Display the live group request quota and reset countdown box on the user overview page.'
        )}
        checked={isEnabled}
        onCheckedChange={handleToggle}
        disabled={updateOption.isPending}
      />
    </SettingsSection>
  )
}
