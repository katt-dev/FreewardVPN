# Adds the VPN to the Xcode project on the macOS build machine, so nobody has
# to open Xcode: the PacketTunnel extension, the Swift bridge in the app,
# the Xray core (WardCore.xcframework) and the Network Extension right.
# Safe to run twice: it does nothing the second time.
require 'xcodeproj'

ios = File.expand_path('..', __dir__)
project = Xcodeproj::Project.open(File.join(ios, 'Runner.xcodeproj'))
app = project.targets.find { |t| t.name == 'Runner' }
exit 0 if project.targets.any? { |t| t.name == 'PacketTunnel' }

core = project.frameworks_group.new_file(File.join(ios, 'WardCore.xcframework'))
netext = project.frameworks_group.new_file('System/Library/Frameworks/NetworkExtension.framework', :sdk_root)

# The app: the bridge file, the right to ask for a VPN, the core.
runner_group = project.main_group['Runner']
app.add_file_references([runner_group.new_file(File.join(ios, 'Runner/Tunnel.swift'))])
app.add_file_references([runner_group.new_file(File.join(ios, 'Runner/Phone.swift'))])
# What the Live Activity shows and its buttons, shared with its extension.
shared = project.main_group.new_group('Shared', 'Shared')
activity_file = shared.new_file('FreewardActivity.swift')
app.add_file_references([activity_file])
runner_group.new_file(File.join(ios, 'Runner/Runner.entitlements'))
app.frameworks_build_phase.add_file_reference(core)
app.frameworks_build_phase.add_file_reference(netext)
app.build_configurations.each do |c|
  c.build_settings['CODE_SIGN_ENTITLEMENTS'] = 'Runner/Runner.entitlements'
  c.build_settings['FRAMEWORK_SEARCH_PATHS'] = ['$(inherited)', '$(PROJECT_DIR)']
  # Go's network code inside WardCore needs the system resolver library.
  # The Live Activity frameworks are newer than the app's lowest iOS, so
  # they are linked weakly: older iPhones just go without it.
  c.build_settings['OTHER_LDFLAGS'] = ['$(inherited)', '-lresolv',
    '-weak_framework', 'ActivityKit', '-weak_framework', 'AppIntents']
end

# The extension iOS runs as the VPN.
tunnel = project.new_target(:app_extension, 'PacketTunnel', :ios, '15.0')
# Flutter builds with a third setting set, Profile, which a new target lacks.
project.build_configurations.map(&:name).each do |config|
  next if tunnel.build_configurations.any? { |c| c.name == config }
  tunnel.add_build_configuration(config, config == 'Debug' ? :debug : :release)
end
group = project.main_group.new_group('PacketTunnel', 'PacketTunnel')
tunnel.add_file_references([group.new_file('PacketTunnelProvider.swift')])
group.new_file('Info.plist')
group.new_file('PacketTunnel.entitlements')
tunnel.frameworks_build_phase.add_file_reference(core)
tunnel.frameworks_build_phase.add_file_reference(netext)
tunnel.build_configurations.each do |c|
  s = c.build_settings
  s['PRODUCT_NAME'] = 'PacketTunnel'
  s['PRODUCT_MODULE_NAME'] = 'PacketTunnel'
  s['PRODUCT_BUNDLE_PACKAGE_TYPE'] = 'XPC!'
  s['WRAPPER_EXTENSION'] = 'appex'
  s['PRODUCT_BUNDLE_IDENTIFIER'] = 'space.freeward.app.PacketTunnel'
  s['INFOPLIST_FILE'] = 'PacketTunnel/Info.plist'
  s['CODE_SIGN_ENTITLEMENTS'] = 'PacketTunnel/PacketTunnel.entitlements'
  s['SWIFT_VERSION'] = '5.0'
  s['IPHONEOS_DEPLOYMENT_TARGET'] = '15.0'
  s['TARGETED_DEVICE_FAMILY'] = '1,2'
  s['FRAMEWORK_SEARCH_PATHS'] = ['$(inherited)', '$(PROJECT_DIR)']
  s['SKIP_INSTALL'] = 'YES'
  s['GENERATE_INFOPLIST_FILE'] = 'NO'
  s['CODE_SIGNING_ALLOWED'] = 'NO'
  s['ENABLE_BITCODE'] = 'NO'
  s['OTHER_LDFLAGS'] = ['$(inherited)', '-lresolv']
end
# The extension carries the same version as the app, read from pubspec.yaml,
# without Flutter's own settings files (those belong to the app alone).
version = File.read(File.join(ios, '..', 'pubspec.yaml'))[/^version:\s*(\S+)/, 1] || '1.0.0+1'
name, number = version.split('+')
tunnel.build_configurations.each do |c|
  c.build_settings['FLUTTER_BUILD_NAME'] = name
  c.build_settings['FLUTTER_BUILD_NUMBER'] = number || '1'
end

# The Live Activity: the connection in the Dynamic Island and on the lock
# screen, with Disconnect and Next server buttons (LiveActivity/).
live = project.new_target(:app_extension, 'LiveActivity', :ios, '16.1')
project.build_configurations.map(&:name).each do |config|
  next if live.build_configurations.any? { |c| c.name == config }
  live.add_build_configuration(config, config == 'Debug' ? :debug : :release)
end
live_group = project.main_group.new_group('LiveActivity', 'LiveActivity')
live.add_file_references([live_group.new_file('FreewardLiveActivity.swift'), activity_file])
live_group.new_file('Info.plist')
live.build_configurations.each do |c|
  s = c.build_settings
  s['PRODUCT_NAME'] = 'LiveActivity'
  s['PRODUCT_MODULE_NAME'] = 'LiveActivity'
  s['PRODUCT_BUNDLE_PACKAGE_TYPE'] = 'XPC!'
  s['WRAPPER_EXTENSION'] = 'appex'
  s['PRODUCT_BUNDLE_IDENTIFIER'] = 'space.freeward.app.LiveActivity'
  s['INFOPLIST_FILE'] = 'LiveActivity/Info.plist'
  s['SWIFT_VERSION'] = '5.0'
  s['IPHONEOS_DEPLOYMENT_TARGET'] = '16.1'
  s['TARGETED_DEVICE_FAMILY'] = '1,2'
  s['SKIP_INSTALL'] = 'YES'
  s['GENERATE_INFOPLIST_FILE'] = 'NO'
  s['CODE_SIGNING_ALLOWED'] = 'NO'
  s['APPLICATION_EXTENSION_API_ONLY'] = 'YES'
  s['ENABLE_BITCODE'] = 'NO'
  s['FLUTTER_BUILD_NAME'] = name
  s['FLUTTER_BUILD_NUMBER'] = number || '1'
end

# The app carries both extensions inside it.
app.add_dependency(tunnel)
app.add_dependency(live)
embed = app.new_copy_files_build_phase('Embed App Extensions')
embed.dst_subfolder_spec = '13' # PlugIns
embed.add_file_reference(tunnel.product_reference).settings = { 'ATTRIBUTES' => ['RemoveHeadersOnCopy'] }
embed.add_file_reference(live.product_reference).settings = { 'ATTRIBUTES' => ['RemoveHeadersOnCopy'] }
# Flutter's own build script must run after the extension is copied in.
app.build_phases.move(embed, app.build_phases.index(app.frameworks_build_phase) + 1)

project.save
puts 'PacketTunnel added'
