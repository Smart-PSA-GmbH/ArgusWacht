#!/usr/bin/env ruby
# Copyright (c) 2026 Smart PSA GmbH
# SPDX-License-Identifier: MIT

require 'xcodeproj'

usage = 'ruby configure_alarm.rb --local-push [--critical-alerts] | --critical-alerts | --reset'
unless ARGV == ['--reset'] || (!ARGV.empty? && (ARGV - %w[--local-push --critical-alerts]).empty?)
  abort usage
end

Dir.chdir(__dir__)
project = Xcodeproj::Project.open('Runner.xcodeproj')
runner = project.targets.find { |target| target.name == 'Runner' }
provider = project.targets.find { |target| target.name == 'ArgusPush' }
local = ARGV.include?('--local-push')
critical = ARGV.include?('--critical-alerts')

# Ordinary Apple development profiles cannot embed a Local Push provider.
# Add the signed extension only after Apple has granted the requested capability.
phase = runner.copy_files_build_phases.find { |item| item.name == 'Embed ArgusPush' }
dependency = runner.dependencies.find { |item| item.target == provider }
if local
  runner.add_dependency(provider) unless dependency
  unless phase
    phase = runner.new_copy_files_build_phase('Embed ArgusPush')
    phase.dst_subfolder_spec = '13'
    build_file = phase.add_file_reference(provider.product_reference)
    build_file.settings = { 'ATTRIBUTES' => ['RemoveHeadersOnCopy'] }
    runner.build_phases.move(phase, 0)
  end
else
  dependency&.remove_from_project
  phase&.remove_from_project
end

[runner, provider].each do |target|
  extension = target == provider
  flags = ['$(inherited)']
  flags << 'LOCAL_PUSH' if extension || local
  flags << 'CRITICAL_ALERTS' if critical
  entitlement = if extension || local
                  critical ? 'ArgusPush/LocalPushCritical.entitlements' : 'ArgusPush/LocalPush.entitlements'
                elsif critical
                  'Runner/CriticalAlerts.entitlements'
                end

  target.build_configurations.each do |config|
    settings = config.build_settings
    if entitlement
      settings['CODE_SIGN_ENTITLEMENTS'] = entitlement
      settings['SWIFT_ACTIVE_COMPILATION_CONDITIONS'] = flags.join(' ')
    else
      settings.delete('CODE_SIGN_ENTITLEMENTS')
      settings.delete('SWIFT_ACTIVE_COMPILATION_CONDITIONS')
    end
  end
end
project.save
file = 'Runner.xcodeproj/project.pbxproj'
text = File.read(file)
unless text.include?('SPDX-License-Identifier')
  File.write(file, text.sub("// !$*UTF8*$!\n", "// !$*UTF8*$!\n// Copyright (c) 2026 Smart PSA GmbH\n// SPDX-License-Identifier: MIT\n\n"))
end
puts "Local Push #{local ? 'on' : 'off'}, Critical Alerts #{critical ? 'on' : 'off'}"
