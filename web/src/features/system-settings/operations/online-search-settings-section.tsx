import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm, type Resolver } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { api } from '@/lib/api'

import {
  SettingsDescription,
  SettingsForm,
  SettingsFormGrid,
  SettingsSwitchContent,
  SettingsSwitchRow,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'

const searchEngine = z.enum(['disabled', 'searxng', 'duckduckgo', 'wikipedia'])
const searchEngineLabels = {
  disabled: 'Disabled',
  searxng: 'SearXNG',
  duckduckgo: 'DuckDuckGo HTML',
  wikipedia: 'Wikipedia (EN)',
} as const
const schema = z.object({
  engine: searchEngine,
  searxngUrl: z.string().optional(),
  searxngEngines: z
    .string()
    .max(256, 'Use at most 256 characters.')
    .regex(
      /^[a-z0-9 ,._-]*$/,
      'Use lowercase engine names separated by commas.'
    )
    .optional(),
  onlineSearchPrice: z.coerce.number().min(0).max(1000).optional(),
  onlineSearchMax: z.coerce.number().int().min(1).max(10).optional(),
  playgroundEnabled: z.boolean().optional(),
  discordEnabled: z.boolean().optional(),
  liveEnabled: z.boolean().optional(),
  blogEnabled: z.boolean().optional(),
  studioEnabled: z.boolean().optional(),
})

type Values = z.infer<typeof schema>
type SearchTestResult = {
  query: string
  count: number
  latency_ms: number
  results: Array<{ title: string; url: string; content: string }>
}

export function OnlineSearchSettingsSection({
  defaultValues,
}: {
  defaultValues: {
    engine?: string
    searxngUrl?: string
    searxngEngines?: string
    onlineSearchPrice?: number
    onlineSearchMax?: number
    playgroundEnabled?: boolean
    discordEnabled?: boolean
    liveEnabled?: boolean
    blogEnabled?: boolean
    studioEnabled?: boolean
  }
}) {
  const { t } = useTranslation()
  const updateOptions = useUpdateOptionsBulk()
  const [testingSearch, setTestingSearch] = useState(false)
  const [searchTestResult, setSearchTestResult] =
    useState<SearchTestResult | null>(null)
  const [searchTestError, setSearchTestError] = useState('')

  const form = useForm<Values>({
    resolver: zodResolver(schema) as unknown as Resolver<Values>,
    defaultValues: {
      engine: searchEngine
        .catch('disabled')
        .parse(defaultValues.engine || 'searxng'),
      searxngUrl: defaultValues.searxngUrl ?? '',
      searxngEngines: defaultValues.searxngEngines ?? '',
      onlineSearchPrice: defaultValues.onlineSearchPrice ?? 0,
      onlineSearchMax: defaultValues.onlineSearchMax ?? 5,
      playgroundEnabled: defaultValues.playgroundEnabled ?? false,
      discordEnabled: defaultValues.discordEnabled ?? false,
      liveEnabled: defaultValues.liveEnabled ?? false,
      blogEnabled: defaultValues.blogEnabled ?? false,
      studioEnabled: defaultValues.studioEnabled ?? false,
    },
  })

  const onSubmit = async (values: Values) => {
    try {
      // One request for the whole card: the toggles and the search engine
      // must be stored together, a partial save made the page look like the
      // save was ignored (and the old values came back on the next refetch).
      await updateOptions.mutateAsync({
        'online_search_setting.engine': values.engine,
        'online_search_setting.searxng_url': String(values.searxngUrl ?? ''),
        'online_search_setting.searxng_engines': String(
          values.searxngEngines ?? ''
        ),
        'online_search_setting.price_per_search': String(
          values.onlineSearchPrice ?? 0
        ),
        'online_search_setting.max_searches': String(
          values.onlineSearchMax ?? 5
        ),
        'playground_setting.web_search_playground_enabled': String(
          Boolean(values.playgroundEnabled)
        ),
        'playground_setting.web_search_discord_enabled': String(
          Boolean(values.discordEnabled)
        ),
        'playground_setting.web_search_live_enabled': String(
          Boolean(values.liveEnabled)
        ),
        'playground_setting.web_search_blog_enabled': String(
          Boolean(values.blogEnabled)
        ),
        'playground_setting.web_search_studio_enabled': String(
          Boolean(values.studioEnabled)
        ),
      })

      form.reset(values)
      toast.success(t('Web search settings saved successfully'))
    } catch {
      toast.error(t('Failed to save settings'))
    }
  }

  const testSearchEngine = async () => {
    const values = form.getValues()
    setTestingSearch(true)
    setSearchTestError('')
    setSearchTestResult(null)
    try {
      const response = await api.post('/api/option/test-search-engine', {
        engine: values.engine,
        searxng_url: values.searxngUrl ?? '',
        searxng_engines: values.searxngEngines ?? '',
        max_results: Math.min(3, values.onlineSearchMax ?? 3),
      })
      if (!response.data?.success) {
        setSearchTestError(response.data?.message || t('Search test failed'))
        return
      }
      setSearchTestResult(response.data.data as SearchTestResult)
    } catch {
      setSearchTestError(t('Search test failed'))
    } finally {
      setTestingSearch(false)
    }
  }

  const engine = form.watch('engine')
  const playgroundEnabled = form.watch('playgroundEnabled')
  const discordEnabled = form.watch('discordEnabled')
  const liveEnabled = form.watch('liveEnabled')
  const blogEnabled = form.watch('blogEnabled')
  const studioEnabled = form.watch('studioEnabled')

  return (
    <SettingsSection title={t('Web Search')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsFormGrid>
            <FormField
              control={form.control}
              name='engine'
              render={({ field }) => (
                <FormItem className='lg:col-span-2'>
                  <FormLabel>{t('Web search engine')}</FormLabel>
                  <div className='flex min-w-0 items-center gap-2'>
                    <Select value={field.value} onValueChange={field.onChange}>
                      <FormControl className='min-w-0 flex-1'>
                        <SelectTrigger className='h-8 w-full min-w-0'>
                          <SelectValue>
                            {t(searchEngineLabels[field.value])}
                          </SelectValue>
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent
                        side='bottom'
                        align='start'
                        alignItemWithTrigger={false}
                      >
                        <SelectItem value='disabled'>
                          {t(searchEngineLabels.disabled)}
                        </SelectItem>
                        <SelectItem value='searxng'>
                          {t(searchEngineLabels.searxng)}
                        </SelectItem>
                        <SelectItem value='duckduckgo'>
                          {t(searchEngineLabels.duckduckgo)}
                        </SelectItem>
                        <SelectItem value='wikipedia'>
                          {t(searchEngineLabels.wikipedia)}
                        </SelectItem>
                      </SelectContent>
                    </Select>
                    <Button
                      type='button'
                      variant='outline'
                      className='h-8 shrink-0'
                      onClick={() => void testSearchEngine()}
                      disabled={testingSearch || engine === 'disabled'}
                    >
                      {testingSearch
                        ? t('Testing search...')
                        : t('Test search engine')}
                    </Button>
                  </div>
                  {(searchTestResult || searchTestError) && (
                    <div
                      role={searchTestError ? 'alert' : 'status'}
                      className='space-y-2 p-3 text-sm'
                    >
                      {searchTestError && (
                        <p className='text-destructive'>{searchTestError}</p>
                      )}
                      {!searchTestError && searchTestResult && (
                        <>
                          <p>
                            {t(
                              'Received {{count}} results in {{latency}} ms.',
                              {
                                count: searchTestResult.count,
                                latency: searchTestResult.latency_ms,
                              }
                            )}
                          </p>
                          {searchTestResult.results.map((result) => (
                            <a
                              key={result.url}
                              href={result.url}
                              target='_blank'
                              rel='noreferrer noopener'
                              className='text-primary block truncate underline'
                            >
                              {result.title || result.url}
                            </a>
                          ))}
                          {searchTestResult.count === 0 && (
                            <p className='text-muted-foreground'>
                              {t(
                                'The search request succeeded but returned no results.'
                              )}
                            </p>
                          )}
                        </>
                      )}
                    </div>
                  )}
                  <FormDescription>
                    {t(
                      'All enabled tools and :online use this engine. Only SearXNG supports image search. Queries are never forwarded to a fallback engine.'
                    )}
                  </FormDescription>
                  <p className='text-muted-foreground text-xs'>
                    {t(
                      'Runs a real query against the selected engine without saving settings.'
                    )}
                  </p>
                  <FormMessage />
                </FormItem>
              )}
            />
            {engine === 'searxng' && (
              <>
                <FormField
                  control={form.control}
                  name='searxngUrl'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('SearXNG URL')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='https://searxng.example.com'
                          {...field}
                          value={field.value ?? ''}
                        />
                      </FormControl>
                      <FormDescription>
                        {t(
                          'Self-hosted SearXNG instance used by the search tools. Leave empty to disable web search everywhere.'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='searxngEngines'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('SearXNG engines')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='bing,yahoo'
                          {...field}
                          value={field.value ?? ''}
                        />
                      </FormControl>
                      <FormDescription>
                        {t(
                          'Comma-separated SearXNG engine names sent with every query (for example bing,yahoo). Leave empty to use all engines enabled on the instance. Avoid engines that are often rate limited or CAPTCHA-gated.'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </>
            )}

            <FormField
              control={form.control}
              name='onlineSearchPrice'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Price per search (USD)')}</FormLabel>
                  <FormControl>
                    <Input
                      type='number'
                      step='0.001'
                      min={0}
                      placeholder='0.002'
                      {...field}
                      value={field.value ?? 0}
                      onChange={(e) => field.onChange(Number(e.target.value))}
                    />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'Charged to the user balance for every search call made by a tool. Set 0 to make the search free.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name='onlineSearchMax'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Max search results')}</FormLabel>
                  <FormControl>
                    <Input
                      type='number'
                      min={1}
                      max={10}
                      {...field}
                      value={field.value ?? 5}
                      onChange={(e) => field.onChange(Number(e.target.value))}
                    />
                  </FormControl>
                  <FormDescription>
                    {t('Maximum results per search (1-10).')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          </SettingsFormGrid>

          <div className='space-y-1'>
            <Label>{t('Where the search tool is available')}</Label>
            <SettingsDescription>
              {t(
                'Tick a surface to give its assistant the web search tool. Unticked surfaces never search the web.'
              )}
            </SettingsDescription>
          </div>

          <SettingsSwitchRow>
            <SettingsSwitchContent>
              <Label>{t('Playground')}</Label>
              <SettingsDescription>
                {t(
                  'Adds the web search tool to the playground chat. Every search is billed at the price above.'
                )}
              </SettingsDescription>
            </SettingsSwitchContent>
            <Switch
              checked={Boolean(playgroundEnabled)}
              onCheckedChange={(checked) =>
                form.setValue('playgroundEnabled', checked, {
                  shouldDirty: true,
                })
              }
            />
          </SettingsSwitchRow>

          <div className='flex min-w-0 flex-col gap-1.5'>
            <SettingsSwitchRow>
              <SettingsSwitchContent>
                <Label>{t('Discord bot')}</Label>
                <SettingsDescription>
                  {t('Gives the Discord bot the same web search tool.')}
                </SettingsDescription>
              </SettingsSwitchContent>
              <Switch
                checked={Boolean(discordEnabled)}
                onCheckedChange={(checked) =>
                  form.setValue('discordEnabled', checked, {
                    shouldDirty: true,
                  })
                }
              />
            </SettingsSwitchRow>
            {discordEnabled && (
              <p className='text-muted-foreground rounded-md border border-amber-500/40 bg-amber-500/5 px-3 py-2 text-xs'>
                {t(
                  'Discord users are not signed in to this site, so the search price cannot always be charged: searches made by unlinked accounts may be free.'
                )}
              </p>
            )}
          </div>

          <div className='flex min-w-0 flex-col gap-1.5'>
            <SettingsSwitchRow>
              <SettingsSwitchContent>
                <Label>{t('Live support')}</Label>
                <SettingsDescription>
                  {t(
                    'Lets the AI live support model search the web when a visitor asks about current information.'
                  )}
                </SettingsDescription>
              </SettingsSwitchContent>
              <Switch
                checked={Boolean(liveEnabled)}
                onCheckedChange={(checked) =>
                  form.setValue('liveEnabled', checked, { shouldDirty: true })
                }
              />
            </SettingsSwitchRow>
            {liveEnabled && (
              <p className='text-muted-foreground rounded-md border border-amber-500/40 bg-amber-500/5 px-3 py-2 text-xs'>
                {t(
                  'Visitors of the live support are often not logged in, so the search price may not be charged for their searches.'
                )}
              </p>
            )}
          </div>

          <div className='flex min-w-0 flex-col gap-1.5'>
            <SettingsSwitchRow>
              <SettingsSwitchContent>
                <Label>{t('Studio')}</Label>
                <SettingsDescription>
                  {t(
                    'Lets the Studio prompt optimizer search the web and the image index before writing the scene. The assistant can look up unknown brands, characters and objects, and attach found images as reference images automatically - great for subjects the model does not know yet.'
                  )}
                </SettingsDescription>
              </SettingsSwitchContent>
              <Switch
                checked={Boolean(studioEnabled)}
                onCheckedChange={(checked) =>
                  form.setValue('studioEnabled', checked, { shouldDirty: true })
                }
              />
            </SettingsSwitchRow>
          </div>

          <div className='flex min-w-0 flex-col gap-1.5'>
            <SettingsSwitchRow>
              <SettingsSwitchContent>
                <Label>{t('Blog generation')}</Label>
                <SettingsDescription>
                  {t(
                    'Lets the AI blog writer search the web and read pages while it drafts an article, so posts carry up-to-date sources.'
                  )}
                </SettingsDescription>
              </SettingsSwitchContent>
              <Switch
                checked={Boolean(blogEnabled)}
                onCheckedChange={(checked) =>
                  form.setValue('blogEnabled', checked, { shouldDirty: true })
                }
              />
            </SettingsSwitchRow>
            {blogEnabled && (
              <p className='text-muted-foreground rounded-md border border-amber-500/40 bg-amber-500/5 px-3 py-2 text-xs'>
                {t(
                  'Blog posts may take much longer to generate because the model searches and reads pages. Every search and every page is billed at the prices above.'
                )}
              </p>
            )}
          </div>

          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOptions.isPending}
            isSaveDisabled={!form.formState.isDirty}
          />
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
